package desk

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// Shell is an interactive-only host. Scripts and JSON keep using native streams.
type Shell struct {
	Rail          *Rail
	Capture       bytes.Buffer
	Width, Height int
	Color         bool
	StartAtTop    bool
	// Load fetches the initial data in the background. The returned function
	// renders on the UI thread, only while the start screen is still current.
	Load     func() func()
	Resize   func(int)
	Prompt   func() string
	Complete func(prefix string, word string) []string
	Execute  func(line string) error
	Done     func(line string) bool
	// Capture navigation state only. Back never re-executes a command.
	Bookmark               func(line string) func() bool
	HasParent              func() bool
	layers                 []layer
	home, demo             bool
	input                  textinput.Model
	screen, prompt, notice string
	busy                   bool
	history                []string
	historyAt, offset      int
	choices                []string
	selected               int
	frozen                 *todo.Snapshot
	taskView               todo.Snapshot
	listView               *todo.Snapshot
}

func Enabled(out io.Writer) bool { return out == os.Stdout && os.Getenv("X_WORK_PLAIN") != "1" }
func Input() textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.SetVirtualCursor(false)
	in.SetWidth(52)
	in.CharLimit = 61440
	in.KeyMap.Paste.SetEnabled(false)
	in.Focus()
	return in
}
func NewShell(demo, color bool) *Shell {
	s := &Shell{Rail: NewRail(demo, false), Width: 100, Height: 28, Color: color && os.Getenv("NO_COLOR") == "", input: Input()}
	s.taskView = s.Rail.State
	s.demo = demo
	return s
}
func (s *Shell) ShowTasks(seen todo.Snapshot) {
	s.listView = &seen
	fmt.Fprintln(&s.Capture, seen.List())
}
func (s *Shell) Todo(ctx context.Context, args []string, tag func(string) (string, todo.Origin, error)) error {
	b := s.Rail.Board
	if b == nil {
		return todo.ErrLogin
	}
	fresh, e := b.Execute(ctx, s.taskView, args, tag)
	if e == nil {
		if _, detail := todo.DetailRef(args); detail {
			fmt.Fprintln(&s.Capture, fresh.List())
		} else {
			s.ShowTasks(fresh)
		}
	}
	return e
}
func Profile(color bool) colorprofile.Profile {
	if !color {
		return colorprofile.ASCII
	}
	return colorprofile.TrueColor
}
func (s *Shell) Run() error {
	if s.StartAtTop {
		s.offset = 1 << 20
	}
	s.screen = s.Capture.String()
	s.Capture.Reset()
	s.prompt = s.Prompt()
	_, e := tea.NewProgram(s, tea.WithColorProfile(Profile(s.Color))).Run()
	if e == nil && s.home {
		return ReturnHome(s.demo, !s.Color)
	}
	return e
}

type loaded struct{ render func() }

func (s *Shell) Init() tea.Cmd {
	var background tea.Cmd
	if load := s.Load; load != nil {
		background = func() tea.Msg { return loaded{load()} }
	}
	return tea.Batch(s.Rail.Init(), s.input.Focus(), background)
}

type finished struct {
	page   *layer
	reset  bool
	err    error
	out    string
	state  todo.Snapshot
	prompt string
}

func (s *Shell) exec(line string, offset int) finished {
	var page *layer
	fields := strings.Fields(line)
	root := len(fields) > 0 && (slices.Contains([]string{"home", "library", "lib", "favorites", "fav", "logout", "login", "login-favorites", "account", "commit", "push"}, fields[0]) || line == "cd /" || line == "cd ~")
	if !root && s.Bookmark != nil {
		if restore := s.Bookmark(line); restore != nil {
			list := s.listView
			page = &layer{screen: s.screen, offset: offset, restore: func() bool {
				if !restore() {
					return false
				}
				s.listView = list
				return true
			}}
		}
	}
	e := s.Execute(line)
	result := finished{err: e, out: s.Capture.String(), prompt: s.Prompt()}
	if e == nil {
		result.reset = root
	}
	if e == nil && result.out != "" && !root {
		result.page = page
	}
	s.Capture.Reset()
	if s.Rail.Board != nil {
		result.state, _ = s.Rail.Board.Read()
	}
	return result
}

type External func() error

func (e External) Run() error        { return e() }
func (External) SetStdin(io.Reader)  {}
func (External) SetStdout(io.Writer) {}
func (External) SetStderr(io.Writer) {}
func (s *Shell) submit(line string) tea.Cmd {
	seen := s.Rail.State
	if s.frozen != nil {
		seen = *s.frozen
	}
	inList := s.onTodoList()
	if inList {
		seen = *s.listView
	}
	if s.Rail.TaskCommand(line, seen, inList) {
		s.input.Reset()
		s.choices = nil
		s.frozen = nil
		return nil
	}
	if nav := Navigate(line); nav != Stay {
		done, next := s.navigate(nav)
		if done {
			return tea.Quit
		}
		if next == "" {
			return nil
		}
		line = next
	}
	if s.Done(line) {
		return tea.Quit
	}
	if line == "" {
		return nil
	}
	if strings.EqualFold(line, "quit") || strings.EqualFold(line, "exit") || line == "q" {
		s.notice = "Pending edits · quit! to discard"
		return nil
	}
	s.taskView = seen
	s.Load = nil
	s.frozen = nil
	s.busy = true
	s.notice = "…"
	s.input.Reset()
	s.choices = nil
	if s.Resize != nil {
		w, _ := Columns(s.Width)
		s.Resize(w)
	}
	v := strings.Fields(line)
	if len(v) != 0 && !strings.ContainsAny(line, "\r\n") && len(v) == 1 && v[0] != "login" {
		s.history = append(s.history, line)
		if len(s.history) > 60 {
			s.history = s.history[1:]
		}
	}
	s.historyAt = len(s.history)
	offset := s.offset
	if NeedsTerminal(line) {
		var result finished
		return tea.Exec(External(func() error { result = s.exec(line, offset); return nil }), func(err error) tea.Msg {
			if err != nil {
				result.err = err
			}
			return result
		})
	}
	return func() tea.Msg { return s.exec(line, offset) }
}
func NeedsTerminal(line string) bool {
	a := strings.Fields(strings.TrimSpace(line))
	if len(a) == 0 {
		return false
	}
	switch a[0] {
	case "read", "open":
		return len(a) == 2 && strings.HasPrefix(strings.ToUpper(a[1]), "WF")
	case "vim", "edit", "recover", "login", "login-favorites", "wechatfile", "wechatfiles", "wf", "cs", "codespace", "ssh", "comment", "reply":
		return true
	case "lib", "library", "fav", "home", "favorites":
		return strings.Contains(line, "--watch")
	}
	return false
}
func (s *Shell) complete(backward bool) {
	if s.Complete == nil {
		return
	}
	line := s.input.Value()
	start := strings.LastIndexAny(line, " \t") + 1
	if len(s.choices) == 0 {
		s.choices = s.Complete(line[:start], line[start:])
		head := strings.ToLower(strings.TrimSpace(line[:start]))
		if head == "todo" {
			for _, key := range []string{"due", "time", "duration", "deadline", "repeat"} {
				if strings.HasPrefix(key, line[start:]) && !slices.Contains(s.choices, key) {
					s.choices = append(s.choices, key)
				}
			}
		}
		if head == "cd" || head == "todo" || head == "todo open" || strings.HasPrefix(head, "todo ") && todo.IsScheduleCommand(strings.TrimPrefix(head, "todo ")) {
			seen := s.Rail.State
			if s.frozen != nil {
				seen = *s.frozen
			}
			if s.onTodoList() {
				seen = *s.listView
			}
			var tasks []string
			for i := range seen.Items {
				ref := fmt.Sprintf("T%02d", i+1)
				if strings.HasPrefix(ref, strings.ToUpper(line[start:])) {
					tasks = append(tasks, ref)
				}
			}
			if s.onTodoList() || head != "cd" {
				s.choices = append(tasks, s.choices...)
			} else {
				s.choices = append(s.choices, tasks...)
			}
		}
		if strings.EqualFold(strings.TrimSpace(line[:start]), "cd") {
			for _, d := range []string{"..", "home"} {
				if strings.HasPrefix(d, line[start:]) && !slices.Contains(s.choices, d) {
					s.choices = append(s.choices, d)
				}
			}
		} else if start == 0 && strings.HasPrefix("cd", line) && !slices.Contains(s.choices, "cd") {
			s.choices = append(s.choices, "cd")
		}
		s.selected = 0
	} else if backward {
		s.selected = (s.selected + len(s.choices) - 1) % len(s.choices)
	} else {
		s.selected = (s.selected + 1) % len(s.choices)
	}
	if len(s.choices) > 0 {
		s.input.SetValue(line[:start] + s.choices[s.selected])
		s.input.CursorEnd()
	}
}

func (s *Shell) onTodoList() bool {
	return s.listView != nil && strings.HasPrefix(strings.TrimSpace(s.screen), "◆  Todoist ·")
}

func (s *Shell) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, ok := s.Rail.Handle(msg); ok {
		if v, edited := msg.(TaskTimeResult); edited && v.err == nil && s.onTodoList() {
			seen := s.Rail.State
			s.listView = &seen
			s.screen = s.Rail.State.List() + "\n"
			s.taskView = s.Rail.State
		}
		return s, cmd
	}
	if !s.busy && s.Rail.TaskInput(msg, s.Width, s.Height, s.frozen) {
		return s, nil
	}
	switch x := msg.(type) {
	case tea.WindowSizeMsg:
		s.Width = max(1, x.Width)
		s.Height = max(1, x.Height)
	case loaded:
		if x.render != nil && s.Load != nil && !s.busy {
			s.Load = nil
			if s.Resize != nil {
				w, _ := Columns(s.Width)
				s.Resize(w)
			}
			x.render()
			if s.Capture.Len() > 0 {
				s.screen = s.Capture.String()
				s.Capture.Reset()
				s.prompt = s.Prompt()
				if s.StartAtTop {
					s.offset = 1 << 20
				}
			}
		}
		return s, nil
	case finished:
		if x.reset {
			s.layers = nil
		}
		if x.page != nil {
			if len(s.layers) >= 40 {
				s.layers[0] = layer{}
				s.layers = s.layers[1:]
			}
			s.layers = append(s.layers, *x.page)
		}
		s.busy = false
		s.notice = ""
		if x.err != nil {
			s.notice = todo.Clean(x.err.Error())
		}
		if x.out != "" {
			s.screen = x.out
			s.offset = 0
			if s.StartAtTop {
				s.offset = 1 << 20
			}
		}
		if x.prompt != "" {
			s.prompt = x.prompt
		}
		if x.state.Sources != nil {
			s.Rail.State = x.state
			s.taskView = x.state
		}
	case tea.MouseWheelMsg:
		if x.Button == tea.MouseWheelUp {
			s.offset += 3
		} else {
			s.offset = max(0, s.offset-3)
		}
	case tea.KeyPressMsg:
		if s.busy {
			return s, nil
		}
		k := x.String()
		switch k {
		case "ctrl+c", "ctrl+q":
			if s.input.Value() != "" {
				s.input.Reset()
				s.choices = nil
				s.frozen = nil
				return s, nil
			}
			return s, s.submit("exit")
		case "enter":
			return s, s.submit(strings.TrimSpace(s.input.Value()))
		case "esc":
			s.input.Reset()
			s.choices = nil
			s.frozen = nil
			s.notice = ""
			return s, nil
		case "pgup":
			s.offset += max(1, s.Height-6)
			return s, nil
		case "pgdown":
			s.offset = max(0, s.offset-max(1, s.Height-6))
			return s, nil
		case "ctrl+home":
			s.offset = 1 << 20
			return s, nil
		case "ctrl+end":
			s.offset = 0
			return s, nil
		case "tab", "shift+tab":
			s.complete(k == "shift+tab")
			return s, nil
		case "up", "down":
			if len(s.choices) > 0 {
				s.complete(k == "up")
				return s, nil
			}
			if k == "up" {
				s.historyAt = max(0, s.historyAt-1)
			} else {
				s.historyAt = min(len(s.history), s.historyAt+1)
			}
			if s.historyAt < len(s.history) {
				s.input.SetValue(s.history[s.historyAt])
				s.input.CursorEnd()
			} else {
				s.input.Reset()
			}
			return s, nil
		}
		s.choices = nil
	}
	s.sizeInput()
	if s.busy {
		return s, nil
	}
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	if s.input.Value() != "" && s.frozen == nil {
		copy := s.Rail.State
		s.frozen = &copy
	}
	if s.input.Value() == "" {
		s.frozen = nil
	}
	return s, cmd
}
func (s *Shell) sizeInput() {
	w, _ := Columns(s.Width)
	prompt := ansi.Truncate(s.prompt, max(6, w/2), "…") + " > "
	s.input.Prompt = Paint(s.Color, "1;38;5;81", prompt)
	s.input.SetWidth(max(3, w-ansi.StringWidth(prompt)-2))
}

// Frame places the OS cursor at the rendered cell, including the prompt,
// scrolling offset and wide characters. Windows IMEs anchor preedit here.
func Frame(body string, cursor *tea.Cursor, row, width, height int) tea.View {
	v := tea.NewView(body)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if cursor != nil && row >= 0 && row < height {
		cursor.Position.X = max(0, min(width-1, cursor.Position.X))
		cursor.Position.Y = row
		cursor.Color = nil
		v.Cursor = cursor
	}
	return v
}
func (s *Shell) View() tea.View {
	if v, ok := s.Rail.TaskView(s.Width, s.Height, s.Color); ok {
		return v
	}
	if s.Height < 7 || s.Width < 26 {
		return Frame("Enlarge terminal · Ctrl+Q", nil, 0, s.Width, s.Height)
	}
	s.sizeInput()
	w, r := Columns(s.Width)
	height := s.Height - 3
	buf := strings.TrimRight(s.screen, "\n")
	lines := strings.Split(ansi.Hardwrap(buf, max(10, w-1), true), "\n")
	if !s.Color {
		for i, v := range lines {
			lines[i] = ansi.Strip(v)
		}
	}
	s.offset = min(s.offset, max(0, len(lines)-height))
	end := len(lines) - s.offset
	visible := append([]string{}, lines[max(0, end-height):end]...)
	for len(visible) < height {
		visible = append(visible, "")
	}
	hint := " cd .. 上一级 · cd home 主页 · Tab 补全 · PgUp/PgDn · Ctrl+Q 退出"
	if len(s.choices) > 0 {
		hint = fmt.Sprintf(" Tab %d/%d  › ", s.selected+1, len(s.choices)) + strings.Join(s.choices[s.selected:min(len(s.choices), s.selected+6)], "  ")
	}
	if s.notice != "" {
		hint = " " + s.notice
	}
	rr := *s.Rail
	if s.frozen != nil {
		rr.State = *s.frozen
	}
	if r == 0 && s.notice == "" && len(s.choices) == 0 {
		hint = fmt.Sprintf(" cd ..  ·  cd home  ·  Todoist %d", len(rr.State.Items))
	}
	visible = append(visible, Paint(s.Color, "38;5;243", strings.Repeat("─", w)), s.input.View(), Paint(s.Color, "38;5;221", hint))
	page := rr.Join(strings.Join(visible, "\n"), s.Width, s.Height, s.Color)
	if !s.Color {
		page = ansi.Strip(page)
	}
	return Frame(page, s.input.Cursor(), height+1, w, s.Height)
}
