package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) ink(code, text string) string    { return desk.Paint(!m.plain, "38;5;"+code, text) }
func (m *model) strong(code, text string) string { return desk.Paint(!m.plain, "1;38;5;"+code, text) }
func (m *model) bar(key string, n float64, color string, w int) string {
	val := pct(n)
	if n >= 90 {
		color = "209"
	}
	if w < 12 {
		return m.strong(color, key+" "+val)
	}
	return m.strong(color, key+" ") + m.ink(color, meter(n, w-12)) + fmt.Sprintf("%7s", val)
}
func (m *model) navigation(w int) string {
	short := []string{"Proc", "Perf", "Hist", "Boot", "Users", "Info", "Svc", "Net"}
	var parts []string
	for i, name := range tabs {
		if w < 93 {
			name = short[i]
		}
		if w < 68 && i != m.page {
			name = ""
		}
		item := fmt.Sprintf(" %d ", i+1)
		if name != "" {
			item += strings.ToUpper(name[:1]) + name[1:] + " "
		}
		if i == m.page {
			if m.plain {
				item = "[" + strings.TrimSpace(item) + "]"
			} else {
				item = desk.Paint(true, "1;38;5;16;48;5;79", item)
			}
		} else {
			item = m.ink("248", item)
		}
		parts = append(parts, item)
	}
	return strings.Join(parts, "")
}
func (m *model) banner(w int) []string {
	tag := m.strong("79", " ◆ X_TASK")
	if m.demo {
		tag += m.strong("221", " DEMO")
	}
	if m.paused {
		tag += m.strong("221", " PAUSED")
	}
	when := m.v.At.Format("15:04:05")
	if m.v.At.IsZero() {
		when = "sampling…"
	}
	tag += m.ink("246", fmt.Sprintf("  /  %d processes  ·  %s  ·  %s", len(m.v.Procs), when, m.interval))
	if w >= 80 {
		tag += m.ink("81", fmt.Sprintf("   ↓ %s", rate(m.v.Down))) + m.ink("114", fmt.Sprintf("   ↑ %s", rate(m.v.Up)))
	}
	rows := []string{tag}
	if m.h >= 12 {
		n := 2
		if w >= 64 {
			n = 4
		}
		step := (w - 1) / n
		cells := []string{m.bar("CPU", m.v.CPU, "81", step), m.bar("RAM", m.v.memPct(), "114", step), m.bar("GPU", m.v.GPU, "177", step), m.bar("DSK", m.v.DiskBusy, "221", step)}
		line := " "
		for _, s := range cells[:n] {
			line += desk.Fit(s, step)
		}
		rows = append(rows, line)
	}
	rows = append(rows, m.navigation(w))
	return rows
}
func (m *model) status() string {
	s := fmt.Sprintf(" %d/%d", min(m.index+1, len(m.rows)), len(m.rows))
	if m.page == processes || m.page == details {
		order := "↓"
		if m.reverse {
			order = "↑"
		}
		s += "  " + order + m.sort
		if m.tree {
			s += "  TREE"
		}
		if m.follow {
			s += "  FOLLOW"
		}
		if m.onlyApps {
			s += "  APPS"
		}
	}
	if m.filter != "" {
		s += "  / " + clean(m.filter)
	}
	if m.scope.label != "" {
		s += "  / " + clean(m.scope.label) + " · Esc back"
	}
	switch m.page {
	case processes, details:
		s += "   D details   S services   O ports"
	case activity:
		s += "   Since " + m.first.Format(time.TimeOnly) + " · I/O totals in this session"
	case startup:
		s += "   :startup enable|disable   :startup-settings"
	case users:
		s += "   :user disconnect|signout"
	case servicesPage:
		s += "   :service start|stop|restart   Enter inspect"
	case portsPage:
		s += "   Local TCP / UDP · F4 filter   Enter inspect"
	case performance:
		s += "   Physical adapters · GPU busiest engine"
	}
	return s
}
func (m *model) preview() ([]string, int) {
	w := max(1, m.width()-2)
	lines := strings.Split(ansi.Hardwrap(m.waiting.label, w, true), "\n")
	n := max(1, m.h-3)
	m.reviewScroll = min(max(0, m.reviewScroll), max(0, len(lines)-n))
	return lines, n
}
func (m *model) View() tea.View {
	if v, ok := m.rail.TaskView(m.w, m.h, !m.plain); ok {
		return v
	}
	w, h := m.width(), m.h
	if h < 7 || w < 24 {
		return desk.Frame(desk.Fit("X_TASK · enlarge · Q", w), nil, 0, m.w, h)
	}
	rows := m.banner(w)
	hint := " F1 Help  F3 Find  F4 Filter  F5 Tree  F6 Sort  F8 Todo  F9 End  : Cmd  Q Quit"
	if m.page == servicesPage {
		hint = " F1 Help  F3 Find  F4 Filter  D Details  O Ports  F9 Stop service  : Cmd  Q Quit"
	}
	if w < 79 {
		hint = " ? Help  / Find  F4 Filter  : Cmd  Q Quit"
	}
	if m.waiting != nil {
		lines, n := m.preview()
		rows = []string{m.strong("221", " ◆ X_TASK · Review")}
		for _, line := range lines[m.reviewScroll:min(len(lines), m.reviewScroll+n)] {
			rows = append(rows, "  "+line)
		}
	} else if m.shown != nil {
		rows = append(rows, m.strong("147", "  ◆ "+strings.ToUpper(tabs[m.page])))
		var lines []string
		for _, s := range m.shown {
			lines = append(lines, strings.Split(ansi.Hardwrap(s, w-2, true), "\n")...)
		}
		n := max(0, h-len(rows)-2)
		m.scroll = min(m.scroll, max(0, len(lines)-n))
		for _, line := range lines[m.scroll:min(len(lines), m.scroll+n)] {
			rows = append(rows, "  "+line)
		}
		hint = " ↑ ↓ Scroll   PgUp PgDn   Esc Back   : Command   Q Quit"
	} else {
		if m.page == performance && h >= 18 {
			for i, key := range []string{"CPU", "RAM", "GPU", "Disk", "Down", "Up"} {
				points := m.trails[i]
				if i >= 4 {
					peak := 1.0
					for _, x := range points {
						peak = max(peak, x)
					}
					scaled := make([]float64, len(points))
					for j, x := range points {
						scaled[j] = x * 100 / peak
					}
					points = scaled
				}
				scale := "0–100%"
				if i >= 4 {
					scale = "relative"
				}
				rows = append(rows, m.ink([]string{"81", "114", "177", "221", "81", "114"}[i], fmt.Sprintf(" %-4s │%s│ %s", key, spark(points, min(w-18, 100)), scale)))
			}
		}
		rows = append(rows, m.ink("147", m.status()), desk.Paint(!m.plain, "1;38;5;117;48;5;235", desk.Fit("  "+m.head, w)))
		n := max(0, h-len(rows)-2)
		if m.index < m.offset {
			m.offset = m.index
		}
		if m.index >= m.offset+n {
			m.offset = max(0, m.index-n+1)
		}
		m.offset = min(m.offset, max(0, len(m.rows)-n))
		if len(m.rows) == 0 && n > 0 {
			msg := "No matches · Esc clears filters"
			if m.scope.label != "" {
				msg = "No matching rows for " + clean(m.scope.label) + " · Esc back"
			}
			if m.v.At.IsZero() {
				msg = "Reading Windows counters…"
			}
			rows = append(rows, m.ink("246", "  "+msg))
		}
		for i := m.offset; i < min(len(m.rows), m.offset+n); i++ {
			r := m.rows[i]
			color := "252"
			switch t := r.item.(type) {
			case proc:
				if t.Session == 0 {
					color = "246"
				}
				if t.Window {
					color = "117"
				}
				if t.CPU >= 10 {
					color = "221"
				}
				if t.Hung {
					color = "203"
				}
			case entry:
				if t.Status == "enabled" {
					color = "114"
				} else {
					color = "246"
				}
			case service:
				if t.State == "running" {
					color = "114"
				} else {
					color = "246"
				}
			case socket:
				if t.State == "listen" {
					color = "221"
				}
			}
			if i == m.index {
				rows = append(rows, desk.Paint(!m.plain, "1;38;5;231;48;5;24", desk.Fit("› "+r.text, w)))
			} else {
				rows = append(rows, "  "+m.ink(color, r.text))
			}
		}
	}
	for len(rows) < h-2 {
		rows = append(rows, "")
	}
	rows = rows[:h-2]
	msg := " " + strings.Repeat("─", max(0, w-2))
	color := "239"
	if len(m.v.Warnings) > 0 {
		msg = " ! " + clean(strings.Join(m.v.Warnings, " · "))
		color = "209"
	}
	if m.notice != "" {
		msg = " " + m.notice
		color = "221"
	}
	var cursor *tea.Cursor
	if m.waiting != nil {
		lines, n := m.preview()
		msg = fmt.Sprintf(" %d–%d / %d", m.reviewScroll+1, min(m.reviewScroll+n, len(lines)), len(lines))
		color = "209"
		hint = " y Confirm   Esc Cancel"
		if m.reviewScroll+n < len(lines) {
			hint = " ↓ Read more   Esc Cancel"
		}
	} else if m.mode != "" {
		prefix := map[string]string{"cmd": ": ", "search": "Find › ", "filter": "Filter › "}[m.mode]
		if m.notice != "" {
			hint = m.notice
		} else {
			hint = " Tab Complete   Enter Accept   Esc Cancel"
		}
		msg = prefix + m.input.View()
		cursor = m.input.Cursor()
		if cursor != nil {
			cursor.Position.X += ansi.StringWidth(prefix)
		}
		color = "81"
	}
	rows = append(rows, m.ink(color, msg), m.ink("221", hint))
	for i := range rows {
		rows[i] = desk.Fit(rows[i], w)
	}
	body := strings.Join(rows, "\n")
	if m.railVisible {
		body = m.rail.Join(body, m.w, h, !m.plain)
	}
	return desk.Frame(body, cursor, h-2, m.w, h)
}
