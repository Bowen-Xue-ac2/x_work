// Package desk renders a fixed Todoist panel next to each X_WORK client.
package desk

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"github.com/charmbracelet/x/ansi"
)

type Rail struct {
	pane    *taskPane
	demo    bool
	Board   *todo.Board
	State   todo.Snapshot
	Alert   string
	Busy    bool
	Offline bool
}
type tick struct{}
type SnapshotMsg struct {
	State todo.Snapshot
	Err   error
}

func NewRail(demo, offline bool) *Rail {
	r := &Rail{Offline: offline, demo: demo}
	if demo {
		r.Board = todo.Demo()
		r.Offline = true
	} else {
		var e error
		r.Board, e = todo.Open()
		if e != nil {
			r.Alert = e.Error()
			return r
		}
	}
	r.State, _ = r.Board.Read()
	return r
}
func clock() tea.Cmd { return tea.Tick(6*time.Second, func(time.Time) tea.Msg { return tick{} }) }
func (r *Rail) Init() tea.Cmd {
	if r == nil || r.Board == nil || r.Offline {
		return nil
	}
	return tea.Batch(clock(), r.Refresh(false))
}
func (r *Rail) Refresh(force bool) tea.Cmd {
	if r.Board == nil || r.Busy || r.Offline {
		return nil
	}
	r.Busy = true
	b := r.Board
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(context.Background(), 24*time.Second)
		defer stop()
		state, err := b.Sync(ctx, force)
		return SnapshotMsg{state, err}
	}
}
func (r *Rail) Handle(msg tea.Msg) (tea.Cmd, bool) {
	switch x := msg.(type) {
	case tea.KeyPressMsg:
		if r.pane != nil && x.String() == "enter" {
			return r.scheduleInput()
		}
	case TaskTimeResult:
		r.finishSchedule(x)
		return nil, true
	case tick:
		if r.Busy {
			return clock(), true
		}
		if r.Alert != "" {
			return tea.Tick(55*time.Second, func(time.Time) tea.Msg { return retry{} }), true
		}
		return tea.Batch(clock(), r.Refresh(false)), true
	case retry:
		r.Alert = ""
		return tea.Batch(clock(), r.Refresh(false)), true
	case SnapshotMsg:
		r.Busy = false
		r.Alert = ""
		if x.Err != nil {
			r.Alert = x.Err.Error()
		}
		if x.State.Sources != nil {
			r.State = x.State
		}
		return nil, true
	}
	return nil, false
}

type retry struct{}

func Paint(color bool, code, text string) string {
	if !color || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}
func Fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	line := ansi.Truncate(s, w, "…")
	return line + strings.Repeat(" ", max(0, w-ansi.StringWidth(line)))
}
func Columns(w int) (left, right int) {
	if w < 72 {
		return max(1, w), 0
	}
	right = min(45, max(25, w/3))
	return w - right - 3, right
}
func (r *Rail) Rows(w, h int, color bool) []string {
	rows := make([]string, max(0, h))
	if h < 1 {
		return rows
	}
	count := len(r.State.Items)
	mint := func(t string) string { return Paint(color, "1;38;5;79", t) }
	soft := func(t string) string { return Paint(color, "38;5;246", t) }
	gold := func(t string) string { return Paint(color, "38;5;221", t) }
	rows[0] = mint("✓  Todoist") + "  " + gold(fmt.Sprint(count))
	if h < 3 {
		return rows
	}
	if r.Alert != "" {
		rows[1] = gold(todo.Clean(r.Alert))
	} else if r.Offline {
		rows[1] = soft("LOCAL · 仅本机")
	} else if r.State.Updated.IsZero() {
		rows[1] = soft("同步中…")
	} else {
		rows[1] = soft("同步 " + r.State.Updated.Local().Format("15:04"))
	}
	pos := 3
	for i, t := range r.State.Items {
		if pos+1 >= h-2 {
			break
		}
		colorKey := map[string]string{"GitHub": "147", "Slack": "177", "WeChat": "78", "Telegram": "75", "WhatsApp": "114", "Mail": "117", "Notion": "111", "X_WORK": "220", "Todoist": "209", "Calendar": "141", "Drive": "219"}[r.State.Source(t)]
		label := Paint(color, "38;5;"+colorKey, r.State.Source(t))
		due := ""
		date := t.When()
		if date == "" && t.Deadline != nil {
			date = todo.Clean(t.Deadline.Date)
		}
		if date != "" {
			today := time.Now().Format("2006-01-02")
			soon := date <= today || strings.HasPrefix(date, today+" ")
			if len(date) == 16 && w < 31 {
				date = date[5:]
			}
			if soon {
				due = gold(date)
			} else {
				due = soft(date)
			}
			if t.When() == "" {
				due = "!" + due
			}
		}
		rows[pos] = gold(fmt.Sprintf("T%02d", i+1)) + " " + label + "  " + due
		rows[pos+1] = "  " + todo.Clean(t.Title)
		pos += 2
		if h >= 21 {
			pos++
		}
	}
	if count == 0 && h > 6 && r.Alert == "" && !r.State.Updated.IsZero() {
		rows[3] = soft("没有待办")
	}
	if h >= 6 {
		rows[h-2] = soft("F8 浏览 · 点击查看详情")
		rows[h-1] = soft("F8 → e 改时间 · todo T01")
	}
	for i, v := range rows {
		rows[i] = Fit(v, w)
	}
	return rows
}
func (r *Rail) Join(body string, width, height int, color bool) string {
	if height <= 0 || width <= 0 {
		return ""
	}
	left, right := Columns(width)
	lines := strings.Split(body, "\n")
	rows := make([]string, height)
	var panel []string
	if right > 0 {
		panel = r.Rows(right, height, color)
	}
	for i := range rows {
		if i < len(lines) {
			rows[i] = lines[i]
		}
		rows[i] = Fit(rows[i], left)
		if right > 0 {
			rows[i] += " " + Paint(color, "38;5;239", "│") + " " + panel[i]
		}
	}
	return strings.Join(rows, "\n")
}
