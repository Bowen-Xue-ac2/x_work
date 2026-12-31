package desk

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"github.com/charmbracelet/x/ansi"
)

// The pane owns the snapshot the user actually selected. Background refreshes
// can update the rail without changing the item under the cursor.
type taskPane struct {
	seen             todo.Snapshot
	index, scroll    int
	detail, fromList bool
	input, alert     string
	saving           bool
}

func (r *Rail) openTasks(seen todo.Snapshot, ref string) {
	p := &taskPane{seen: seen, fromList: ref == ""}
	r.pane = p
	if ref != "" {
		p.pick(ref)
	}
}
func (p *taskPane) pick(ref string) {
	t, e := p.seen.Pick(ref)
	if e != nil {
		p.alert = e.Error()
		return
	}
	for i, v := range p.seen.Items {
		if v.ID == t.ID {
			p.index, p.scroll, p.detail, p.alert = i, 0, true, ""
			return
		}
	}
}

// TaskCommand is deliberately read-only. A bare numeric row after "todo"
// belongs to the host's tag action, not the task list.
func (r *Rail) TaskCommand(line string, seen todo.Snapshot, inList bool) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	if strings.EqualFold(fields[0], "todo") || strings.EqualFold(fields[0], "t") {
		if ref, ok := todo.DetailRef(fields[1:]); ok && ref != "" {
			r.openTasks(seen, ref)
			return true
		}
		return false
	}
	if len(fields) == 2 && (fields[0] == "open" || fields[0] == "read" || fields[0] == "cd") &&
		(todo.TaskRef(fields[1]) || inList && fields[0] != "cd" && todo.TaskRef("T"+fields[1])) {
		r.openTasks(seen, fields[1])
		return true
	}
	if len(fields) == 1 && todo.TaskRef(fields[0]) {
		r.openTasks(seen, fields[0])
		return true
	}
	return false
}

func (r *Rail) CloseTasks() { r.pane = nil }

func (r *Rail) TaskInput(msg tea.Msg, w, h int, frozen *todo.Snapshot) bool {
	seen := r.State
	if frozen != nil {
		seen = *frozen
	}
	p := r.pane
	if p == nil {
		switch v := msg.(type) {
		case tea.KeyPressMsg:
			if v.String() == "f8" {
				r.openTasks(seen, "")
				return true
			}
		case tea.MouseClickMsg:
			left, right := Columns(w)
			if right == 0 || v.Button != tea.MouseLeft || v.X < left+3 || v.X >= w || v.Y < 0 || v.Y >= h {
				return false
			}
			idx := railTaskAt(v.Y, h)
			if idx >= 0 && idx < len(seen.Items) {
				r.openTasks(seen, fmt.Sprint(idx+1))
			} else {
				r.openTasks(seen, "")
			}
			return true
		}
		return false
	}
	move := func(delta int) {
		if p.input != "" || p.saving {
			return
		}
		if p.detail {
			p.scroll = max(0, p.scroll+delta)
		} else {
			p.index = max(0, min(len(p.seen.Items)-1, p.index+delta))
		}
	}
	back := func() {
		if p.detail && p.fromList {
			p.detail = false
			p.scroll = 0
			p.input = ""
			p.alert = ""
		} else {
			r.pane = nil
		}
	}
	switch v := msg.(type) {
	case tea.MouseWheelMsg:
		if v.Button == tea.MouseWheelUp {
			move(-3)
		} else {
			move(3)
		}
	case tea.MouseClickMsg:
		if v.Button == tea.MouseLeft && !p.detail && p.input == "" && !p.saving && v.Y >= 2 && v.Y < h-1 {
			i := p.scroll + v.Y - 2
			if i < len(p.seen.Items) {
				p.pick(fmt.Sprint(i + 1))
			}
		}
	case tea.KeyPressMsg:
		k := v.String()
		if p.saving {
			return true
		}
		if p.input != "" && (k == "right" || k == "left") {
			return true
		}
		if k == "esc" && p.input != "" {
			p.input, p.alert = "", ""
			return true
		}
		if k == "e" && p.input == "" && len(p.seen.Items) > 0 {
			p.input = "time "
			p.alert = ""
			return true
		}
		switch k {
		case "esc", "left":
			back()
		case "ctrl+q", "ctrl+c", "f8", "q":
			r.pane = nil
		case "up":
			move(-1)
		case "down":
			move(1)
		case "pgup":
			move(-max(1, h-4))
		case "pgdown":
			move(max(1, h-4))
		case "home":
			move(-1 << 28)
		case "end":
			move(1 << 28)
		case "backspace":
			if p.input != "" {
				runes := []rune(p.input)
				p.input = string(runes[:len(runes)-1])
			}
		case "enter", "right":
			line := strings.TrimSpace(p.input)
			p.input = ""
			if Navigate(line) == Parent || line == ".." {
				back()
				break
			}
			if line == "" {
				if p.detail {
					back()
				} else {
					p.pick(fmt.Sprint(p.index + 1))
				}
				break
			}
			if !r.TaskCommand(line, p.seen, true) {
				p.pick(line)
			} else {
				r.pane.fromList = p.fromList
			}
		default:
			if k == "space" {
				k = " "
			}
			if len([]rune(k)) == 1 && len(p.input) < 512 {
				if k == " " {
					p.input += k
				} else {
					p.input += todo.Clean(k)
				}
				p.alert = ""
			}
		}
	case tea.PasteMsg:
		if !p.saving && len(p.input)+len(v.Content) <= 512 {
			p.input += todo.Clean(v.Content)
			p.alert = ""
		}
	case tea.MouseMotionMsg, tea.MouseReleaseMsg:
	default:
		return false
	}
	return true
}

func railTaskAt(y, h int) int {
	step := 2
	if h >= 21 {
		step = 3
	}
	if y < 3 || (y-3)%step > 1 || y-(y-3)%step+1 >= h-2 {
		return -1
	}
	return (y - 3) / step
}

func (r *Rail) TaskView(w, h int, color bool) (tea.View, bool) {
	p := r.pane
	if p == nil {
		return tea.View{}, false
	}
	if w < 18 || h < 5 {
		return Frame("Todoist · Esc", nil, 0, w, h), true
	}
	lines := []string{Paint(color, "1;38;5;79", fmt.Sprintf(" ◆ Todoist · %d", len(p.seen.Items))), Paint(color, "38;5;239", strings.Repeat("─", w))}
	var body []string
	room := h - 3
	hint := " ↑↓ 选择 · Enter 详情 · e 设置时间 · Esc 返回"
	if p.detail {
		text, _ := p.seen.Detail(fmt.Sprint(p.index + 1))
		body = strings.Split(ansi.Hardwrap(text, w-2, true), "\n")
		hint = " e 设置时间 · due 明天 09:00 · duration 30m · deadline 明天 · Esc 返回"
	} else {
		for i, t := range p.seen.Items {
			timing := t.Timing()
			if timing != "" {
				timing += "  "
			}
			line := fmt.Sprintf(" T%02d  %-8s  %s%s", i+1, p.seen.Source(t), timing, todo.Clean(t.Title))
			if i == p.index {
				line = Paint(color, "1;7;38;5;81", "›"+line[1:])
			}
			body = append(body, line)
		}
		if len(body) == 0 {
			text := "  暂无待办"
			if r.Alert != "" {
				text = "  " + todo.Clean(r.Alert)
			}
			body = []string{text}
		}
		p.scroll = max(p.index-room+1, min(p.scroll, p.index))
	}
	p.scroll = max(0, min(p.scroll, len(body)-room))
	lines = append(lines, body[p.scroll:min(len(body), p.scroll+room)]...)
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	if p.input != "" {
		hint = " › " + p.input + "▏"
		if p.input == "time " {
			hint += "  14:30 / 明天 09:00 / clear · Enter 保存"
		}
	}
	if p.alert != "" {
		hint = p.alert
	}
	lines = append(lines, Paint(color, "38;5;221", hint))
	for i := range lines {
		lines[i] = Fit(lines[i], w)
	}
	return Frame(strings.Join(lines, "\n"), nil, 0, w, h), true
}
