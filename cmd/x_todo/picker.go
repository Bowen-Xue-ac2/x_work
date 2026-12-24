package main

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/charmbracelet/x/ansi"
)

type picker struct {
	width, height, index, choice int
	rail                         *desk.Rail
	color                        bool
}

var apps = []struct{ key, name, detail, shade string }{
	{"1", "x_mail", "Inbox", "79"},
	{"2", "x_chat", "Slack + WeChat", "114"},
	{"3", "x_notion", "Notes · WeChatFile", "111"},
	{"4", "x_vpn", "VPN control", "221"},
	{"5", "x_git", "GitHub", "209"},
	{"T", "x_todo", "Todoist", "177"},
}

func (p *picker) Init() tea.Cmd { return p.rail.Init() }
func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if c, ok := p.rail.Handle(msg); ok {
		return p, c
	}
	switch x := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = x.Width
		p.height = x.Height
	case tea.KeyPressMsg:
		switch strings.ToLower(x.String()) {
		case "up", "k":
			p.index = (p.index + len(apps) - 1) % len(apps)
		case "down", "j":
			p.index = (p.index + 1) % len(apps)
		case "esc", "ctrl+c", "ctrl+q", "q":
			return p, tea.Quit
		case "enter":
			p.choice = p.index + 1
			return p, tea.Quit
		case "6":
			p.choice = 2
			return p, tea.Quit
		case "r":
			return p, p.rail.Refresh(true)
		default:
			for i, v := range apps {
				if strings.EqualFold(x.String(), v.key) {
					p.choice = i + 1
					return p, tea.Quit
				}
			}
		}
	}
	return p, nil
}
func (p *picker) View() tea.View {
	paint := func(code, s string) string { return desk.Paint(p.color, code, s) }
	if p.width < 28 || p.height < 10 {
		return desk.Frame("X_WORK · 1–5  T   Q", nil, 0, p.width, p.height)
	}
	left, r := desk.Columns(p.width)
	lines := []string{"", paint("1;38;5;79", "   ◆  X_WORK") + paint("38;5;246", "    /    Workspaces"), ""}
	for i, app := range apps {
		mark := "  "
		if i == p.index {
			mark = paint("1;38;5;221", "› ")
		}
		name := paint("1;38;5;"+app.shade, fmt.Sprintf("%s   %-11s", app.key, app.name))
		line := " " + mark + name + paint("38;5;249", app.detail)
		lines = append(lines, ansi.Truncate(line, left, "…"))
		if p.height >= 21 {
			lines = append(lines, "")
		}
	}
	lines = append(lines, "", paint("38;5;248", "   ↑ ↓  Enter    T  Todo    R  Sync    Q  Quit"))
	if r == 0 {
		lines = append(lines, p.rail.Rows(left, max(1, p.height-len(lines)), p.color)...)
	}
	return desk.Frame(p.rail.Join(strings.Join(lines, "\n"), p.width, p.height, p.color), nil, 0, left, p.height)
}
func showPicker(demo, color bool) error {
	p := &picker{width: 100, height: 26, rail: desk.NewRail(demo, false), color: color}
	if _, e := tea.NewProgram(p, tea.WithColorProfile(desk.Profile(color))).Run(); e != nil {
		return e
	}
	// The wrapper owns client lifetimes. Returning a code keeps the user's
	// terminal streams intact, including while launching another TUI or Vim.
	if p.choice > 0 {
		os.Exit(10 + p.choice)
	}
	return nil
}
