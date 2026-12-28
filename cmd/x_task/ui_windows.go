package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
)

type update struct {
	v   snapshot
	err error
}
type tick uint64
type waitResult struct {
	pid   ident
	lines []string
	err   error
}
type actionResult struct {
	err   error
	label string
}
type reader struct {
	mu     sync.Mutex
	s      sampler
	closed bool
}

func (r *reader) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed {
		r.closed = true
		r.s.close()
	}
}

type model struct {
	config
	scope                                           relation
	path                                            []priorView
	inspected, editing                              any
	commandMode                                     bool
	generation                                      uint64
	rail                                            *desk.Rail
	reader                                          *reader
	v                                               snapshot
	w, h, index, offset, scroll                     int
	head, notice, mode, find, restore               string
	rows                                            []row
	shown                                           []string
	input                                           textinput.Model
	waiting                                         *pending
	reviewScroll                                    int
	busy, acting, paused, home, follow, railVisible bool
	trails                                          [6][]float64
	first                                           time.Time
}

func newModel(c config) *model {
	m := &model{config: c, rail: desk.NewRail(c.demo, false), reader: &reader{}, w: 120, h: 30, railVisible: true, input: desk.Input(), first: time.Now()}
	m.input.CharLimit = 512
	if c.demo {
		m.accept(example())
	}
	return m
}
func (m *model) close() { m.reader.close() }
func (m *model) refresh(force bool) tea.Cmd {
	if m.demo || m.busy || m.acting || m.paused && !force {
		return nil
	}
	m.busy = true
	r := m.reader
	return func() tea.Msg {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return nil
		}
		// Render the process list first. Loading optional GPU and disk
		// counters can otherwise block the first frame for several seconds.
		if r.s.perf == nil && !r.s.last.IsZero() {
			r.s.perf = newCounters()
		}
		v, e := r.s.sample(force)
		return update{v, e}
	}
}
func (m *model) clock() tea.Cmd {
	m.generation++
	generation := m.generation
	return tea.Tick(m.interval, func(time.Time) tea.Msg { return tick(generation) })
}
func (m *model) Init() tea.Cmd {
	if m.demo {
		return nil
	}
	return tea.Batch(m.refresh(true), m.rail.Init())
}
func (m *model) width() int {
	if !m.railVisible {
		return m.w
	}
	w, _ := desk.Columns(m.w)
	return w
}
func (m *model) selection() row {
	if m.index < 0 || m.index >= len(m.rows) {
		return row{}
	}
	return m.rows[m.index]
}
func (m *model) rebuild() {
	old := m.selection()
	m.head, m.rows = m.list(m.v, max(1, m.width()-2))
	if m.scope.label != "" {
		m.rows = slices.DeleteFunc(m.rows, func(r row) bool { return !m.scope.matches(r) })
	}
	if m.follow && old.key != "" {
		i := slices.IndexFunc(m.rows, func(r row) bool { return r.key == old.key })
		if i >= 0 {
			m.index = i
		} else {
			m.follow = false
			m.notice = "Follow ended · target left this list"
		}
	}
	m.index = min(max(0, len(m.rows)-1), max(0, m.index))
}
func (m *model) accept(v snapshot) {
	m.v = v
	for i, v := range []float64{v.CPU, v.memPct(), v.GPU, v.DiskBusy, v.Down, v.Up} {
		a := append(m.trails[i], v)
		m.trails[i] = a[max(0, len(a)-120):]
	}
	m.rebuild()
}
func (m *model) goTo(n int) {
	m.scope = relation{}
	m.path = nil
	m.page = n
	m.index = 0
	m.offset = 0
	m.scroll = 0
	m.filter = ""
	m.find = ""
	m.shown = nil
	m.follow = false
	m.onlyApps = false
	m.notice = ""
	m.rebuild()
}
func (m *model) gotoKey(key string) {
	for i, r := range m.rows {
		if r.key == key {
			m.index = i
			return
		}
	}
}
func (m *model) move(d int) {
	if m.shown != nil {
		m.scroll = min(max(0, len(m.shown)-1), max(0, m.scroll+d))
		return
	}
	m.index = min(max(0, len(m.rows)-1), max(0, m.index+d))
}
func (m *model) begin(mode, value string) {
	m.editing = m.selection().item
	if m.shown != nil {
		m.editing = m.inspected
	}
	m.mode = mode
	m.restore = m.filter
	m.input.SetValue(value)
	m.input.CursorEnd()
	m.input.Focus()
	m.notice = ""
}
func (m *model) search(next bool) {
	if m.find == "" {
		return
	}
	for j := range len(m.rows) {
		i := (m.index + j) % len(m.rows)
		if next {
			i = (i + 1) % len(m.rows)
		}
		r := m.rows[i]
		if match(r.text+" "+r.search, m.find) {
			m.index = i
			m.notice = "Find " + m.find + " · F3 next"
			return
		}
	}
	m.notice = "No matches"
}
func (m *model) open(item any) {
	if item == nil {
		return
	}
	m.inspected = item
	if p, ok := processTarget(m.v, item); ok {
		if _, isService := item.(service); !isService {
			m.inspected = p
		}
	}
	m.shown = describe(m.v, item, m.demo)
	m.scroll = 0
	if len(m.shown) > 0 {
		m.shown = append([]string{"Snapshot  " + m.v.At.Format("15:04:05") + "   ·   Esc back"}, m.shown...)
	}
}
func (m *model) sortBy(key string) {
	if !slices.Contains(keys, key) {
		m.notice = "sort " + strings.Join(keys, " ")
		return
	}
	m.sort = key
	m.reverse = false
	m.rebuild()
}
func (m *model) stage(line string) {
	if m.demo {
		m.notice = "Demo · changes disabled"
		return
	}
	if m.acting || m.waiting != nil {
		return
	}
	target := m.selection().item
	if m.commandMode {
		target = m.editing
	}
	p, e := plan(m.v, line, target)
	if e != nil {
		m.notice = e.Error()
		return
	}
	m.waiting = &p
	m.reviewScroll = 0
}
func (m *model) command(line string) tea.Cmd {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}
	if nav := desk.Navigate(line); nav != desk.Stay {
		if nav == desk.Home {
			m.home = true
			return tea.Quit
		}
		if m.shown != nil {
			m.shown = nil
			m.scroll = 0
			return nil
		}
		if m.returnToSource() {
			return nil
		}
		if m.page != processes || m.filter != "" || m.tree {
			m.tree = false
			m.goTo(processes)
			return nil
		}
		m.home = true
		return tea.Quit
	}
	if m.rail.TaskCommand(line, m.rail.State, false) {
		return nil
	}
	f := strings.Fields(line)
	op := strings.ToLower(f[0])
	arg := strings.TrimSpace(line[len(f[0]):])
	if i := pageNum(op); i >= 0 && arg == "" {
		m.goTo(i)
		return nil
	}
	switch op {
	case "q", "quit", "exit":
		return tea.Quit
	case "help", "?":
		m.scroll = 0
		m.inspected = nil
		m.shown = strings.Split(help, "\n")
	case "cd":
		if n := pageNum(arg); n >= 0 {
			m.goTo(n)
		} else if p, e := pidTarget(m.v, arg); e == nil {
			m.goTo(details)
			m.gotoKey(pidKey(p))
			m.open(p)
		} else {
			m.notice = "cd " + strings.Join(tabs, " · ")
		}
	case "goto":
		m.related(pageNum(arg))
	case "filter":
		m.filter = arg
		m.index = 0
		m.rebuild()
	case "sort":
		m.sortBy(arg)
	case "interval":
		d, e := interval(arg)
		if e != nil {
			m.notice = e.Error()
		} else {
			m.interval = d
			m.notice = "Update " + d.String()
		}
	case "wait":
		p, ok := processTarget(m.v, m.editing)
		if arg != "" {
			var err error
			p, err = pidTarget(m.v, arg)
			ok = err == nil
		}
		if !ok {
			m.notice = "wait PID"
			return nil
		}
		m.inspected = p
		m.scroll = 0
		m.shown = []string{"Checking Windows wait chains…"}
		demo := m.demo
		return func() tea.Msg { lines, err := waits(p, demo); return waitResult{p.ident, lines, err} }
	case "show", "open":
		if arg == "" {
			m.open(m.selection().item)
		} else if p, e := pidTarget(m.v, arg); e == nil {
			m.goTo(details)
			m.gotoKey(pidKey(p))
			m.open(p)
		} else {
			m.notice = e.Error()
		}
	case "refresh":
		return m.refresh(true)
	case "clear":
		m.filter = ""
		m.find = ""
		m.onlyApps = false
		m.rebuild()
	case "tree":
		m.tree = !m.tree
		m.rebuild()
	case "rail":
		m.railVisible = !m.railVisible
		m.rebuild()
	case "todo", "t":
		m.rail.TaskInput(tea.KeyPressMsg{Code: tea.KeyF8}, m.w, m.h, nil)
	default:
		m.stage(line)
	}
	return nil
}
func (m *model) complete() {
	line := m.input.Value()
	prefix, part := "", line
	choices := []string{"cd ", "goto ", "wait ", "show ", "filter ", "sort ", "interval ", "tree", "rail", "refresh", "todo ", "run ", "end ", "endtree ", "priority ", "affinity ", "eco ", "switch", "close", "minimize", "maximize", "restore", "location", "properties", "user ", "service ", "startup ", "native", "startup-settings", "resmon", "services-console", "help", "quit"}
	if a, b, ok := strings.Cut(line, " "); ok {
		prefix = a + " "
		part = b
		switch a {
		case "cd":
			choices = append(slices.Clone(tabs), "..", "home")
		case "goto":
			choices = []string{"processes", "history", "details", "users", "services", "ports"}
		case "sort":
			choices = keys
		case "service":
			choices = []string{"start", "stop", "restart", "pause", "continue"}
		case "startup":
			choices = []string{"enable", "disable"}
		case "user":
			choices = []string{"disconnect", "signout"}
		case "priority":
			choices = []string{"idle", "below", "normal", "above", "high"}
		case "eco":
			choices = []string{"on", "off"}
		case "todo":
			choices = nil
			for i := range m.rail.State.Items {
				choices = append(choices, fmt.Sprintf("T%02d", i+1))
			}
		default:
			choices = nil
			for _, p := range m.v.Procs {
				choices = append(choices, fmt.Sprint(p.PID))
			}
		}
	}
	var hits []string
	for _, s := range choices {
		if strings.HasPrefix(s, part) {
			hits = append(hits, s)
		}
	}
	if len(hits) == 1 {
		m.input.SetValue(prefix + hits[0])
		m.input.CursorEnd()
		m.notice = ""
	} else {
		m.notice = strings.Join(hits, "  ")
	}
}
func (m *model) typing(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc":
			if m.mode == "filter" {
				m.filter = m.restore
				m.rebuild()
			}
			m.mode = ""
			m.notice = ""
			return nil
		case "tab":
			if m.mode == "cmd" {
				m.complete()
			}
			return nil
		case "enter":
			mode, value := m.mode, m.input.Value()
			m.mode = ""
			m.notice = ""
			switch mode {
			case "cmd":
				m.commandMode = true
				defer func() { m.commandMode = false; m.editing = nil }()
				return m.command(value)
			case "search":
				m.find = value
				m.search(false)
			case "filter":
				m.filter = value
				m.rebuild()
			}
			return nil
		}
	}
	var job tea.Cmd
	m.input, job = m.input.Update(msg)
	if m.mode == "filter" {
		m.filter = m.input.Value()
		m.index = 0
		m.rebuild()
	}
	return job
}
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if job, ok := m.rail.Handle(msg); ok {
		return m, job
	}
	if m.waiting == nil && m.mode == "" && m.rail.TaskInput(msg, m.w, m.h, nil) {
		return m, nil
	}
	switch x := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = max(1, x.Width), max(1, x.Height)
		m.input.SetWidth(max(8, m.width()-11))
		m.rebuild()
	case update:
		m.busy = false
		if x.err != nil {
			m.notice = x.err.Error()
		} else {
			m.accept(x.v)
		}
		return m, m.clock()
	case tick:
		if uint64(x) != m.generation {
			return m, nil
		}
		if m.busy {
			return m, nil
		}
		if m.paused || m.acting || m.waiting != nil {
			return m, m.clock()
		}
		return m, m.refresh(false)
	case waitResult:
		if p, ok := m.inspected.(proc); ok && x.pid == p.ident && len(m.shown) == 1 && m.shown[0] == "Checking Windows wait chains…" {
			if x.err != nil {
				m.shown = []string{clean(x.err.Error())}
			} else {
				m.shown = x.lines
			}
		}
	case actionResult:
		m.acting = false
		m.notice = "Requested · " + x.label
		if x.err != nil {
			m.notice = "! " + clean(x.err.Error())
		}
		return m, m.refresh(true)
	case tea.MouseWheelMsg:
		if m.waiting == nil && m.mode == "" {
			if x.Button == tea.MouseWheelUp {
				m.move(-3)
			} else {
				m.move(3)
			}
		}
	case tea.KeyPressMsg:
		k := x.String()
		if k == "ctrl+c" || k == "ctrl+q" {
			return m, tea.Quit
		}
		if m.waiting != nil {
			lines, n := m.preview()
			switch k {
			case "down", "pgdown", "up", "pgup", "end", "home":
				by := map[string]int{"down": 1, "pgdown": n, "up": -1, "pgup": -n, "end": len(lines), "home": -len(lines)}
				m.reviewScroll = min(max(0, len(lines)-n), max(0, m.reviewScroll+by[k]))
				return m, nil
			case "y":
				if x.IsRepeat || m.width() < 24 || m.h < 7 || m.reviewScroll+n < len(lines) {
					return m, nil
				}
			}
			p := *m.waiting
			m.waiting = nil
			if k != "y" {
				m.notice = "Cancelled"
				return m, nil
			}
			m.acting = true
			m.notice = "Working…"
			return m, func() tea.Msg { return actionResult{p.call(), p.label} }
		}
		if m.mode != "" {
			return m, m.typing(msg)
		}
		m.notice = ""
		if k == "q" || k == "f10" {
			return m, tea.Quit
		}
		if k == "esc" || k == "backspace" {
			if m.shown != nil {
				m.shown = nil
				m.scroll = 0
			} else if m.filter != "" || m.onlyApps {
				m.filter = ""
				m.onlyApps = false
				m.rebuild()
			} else if m.returnToSource() {
				return m, nil
			} else if m.page != 0 {
				m.goTo(0)
			} else {
				return m, tea.Quit
			}
			return m, nil
		}
		switch k {
		case "up", "k":
			m.move(-1)
		case "down", "j":
			m.move(1)
		case "alt+n":
			m.begin("cmd", "run ")
		case "ctrl+f":
			m.begin("filter", m.filter)
		case "d", "D", "shift+d":
			m.related(details)
		case "s", "S", "shift+s":
			m.related(servicesPage)
		case "o", "O", "shift+o":
			m.related(portsPage)
		case "pgdown":
			m.move(max(1, m.h-9))
		case "pgup":
			m.move(-max(1, m.h-9))
		case "home":
			m.move(-1 << 20)
		case "end":
			m.move(1 << 20)
		case "f1", "?", "h":
			m.inspected = nil
			m.shown = strings.Split(help, "\n")
			m.scroll = 0
		case ":", "c":
			value := ""
			if k == "c" {
				value = "c"
			}
			m.begin("cmd", value)
		case "tab", "right":
			m.goTo((m.page + 1) % len(tabs))
		case "shift+tab", "left":
			m.goTo((m.page + len(tabs) - 1) % len(tabs))
		default:
			if m.shown != nil {
				return m, nil
			}
			switch k {
			case "enter":
				m.open(m.selection().item)
			case "space", " ":
				m.paused = !m.paused
			case "r":
				return m, m.refresh(true)
			case "f2":
				m.inspected = nil
				m.shown = []string{"SETUP · Enter commands with : and use Tab to complete", "Refresh    :interval 2s    250ms … 60s", "Panel      :rail   ·   F8 Todoist", "Sort       :sort " + strings.Join(keys, " "), "Columns    1 Processes · 6 Details · select + Enter for full data", "Filter     :filter name|pid|!exclude   ·   :clear", "Sessions   :filter sid:1   ·   :cd users", "Color      --no-color or NO_COLOR=1", "Esc back"}
				m.scroll = 0
			case "f3", "/":
				if k == "f3" && m.find != "" {
					m.search(true)
				} else {
					m.begin("search", "")
				}
			case "f4", "\\":
				m.begin("filter", m.filter)
			case "f5", "t":
				m.tree = !m.tree
				m.rebuild()
			case "f6", ">", "<":
				step := 1
				if k == "<" {
					step = -1
				}
				m.sortBy(keys[(slices.Index(keys, m.sort)+step+len(keys))%len(keys)])
			case "f9", "delete":
				if m.page == servicesPage {
					// A shared service host can own many unrelated services.
					m.stage("service stop")
				} else {
					m.stage("end")
				}
			case "f7", "]", "[":
				if p, ok := processTarget(m.v, m.selection().item); ok && !m.demo {
					d, e := inspect(p)
					if e != nil {
						m.notice = e.Error()
						break
					}
					names := []string{"idle", "below", "normal", "above", "high"}
					n := slices.Index(names, d.Priority)
					if n < 0 {
						m.notice = "Priority unavailable"
						break
					}
					if k == "[" {
						n--
					} else {
						n++
					}
					if n >= 0 && n < len(names) {
						m.stage("priority " + names[n])
					}
				}
			case "f", "F", "shift+f":
				m.follow = !m.follow
			case "a", "A", "shift+a":
				m.onlyApps = !m.onlyApps
				m.rebuild()
			case "+", "-":
				if p, ok := m.selection().item.(proc); ok {
					m.tree = true
					m.collapsed[p.ident] = k == "-"
					m.rebuild()
				}
			case "i", "I", "shift+i":
				m.reverse = !m.reverse
				m.rebuild()
			case "m", "M", "shift+m":
				m.sortBy("mem")
			case "p", "P", "shift+p":
				m.sortBy("cpu")
			case "n", "N", "shift+n":
				m.sortBy("pid")
			case "T", "shift+t":
				m.sortBy("time")
			default:
				if i, e := strconv.Atoi(k); e == nil && i >= 1 && i <= len(tabs) {
					m.goTo(i - 1)
				}
			}
		}
	default:
		if m.mode != "" {
			return m, m.typing(msg)
		}
	}
	return m, nil
}
