package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/todo"
)

type picker struct {
	width, height, index, choice             int
	rail                                     *desk.Rail
	color, demo                              bool
	readers                                  *readers
	clientDir                                string
	draining                                 sync.WaitGroup
	feeds                                    [desk.FeedSlots]desk.Feed
	busy                                     [desk.FeedSlots]bool
	next                                     [desk.FeedSlots]time.Time
	now                                      time.Time
	items, visible                           []desk.Activity
	focus, detail, editing, tagging, opening bool
	field                                    textinput.Model
	row, filter, offset                      int
	query, notice                            string
}

var apps = []struct{ key, name, detail, shade string }{
	{"1", "x_mail", "Inbox", "81"},
	{"2", "x_chat", "5 workspaces", "114"},
	{"3", "x_notion", "Library", "111"},
	{"4", "x_vpn", "Network", "221"},
	{"5", "x_git", "GitHub", "209"},
	{"6", "x_cal", "Calendar", "147"},
	{"7", "x_drive", "Cloud files", "219"},
	{"8", "x_task", "Task manager", "79"},
	{"T", "x_todo", "Todoist", "177"},
}

type tagged struct {
	snapshot todo.Snapshot
	err      error
}
type resumed struct {
	err     error
	renewal bool
}

func newHome(demo, color bool) *picker {
	p := &picker{width: 100, height: 28, rail: desk.NewRail(demo, false), demo: demo, color: color, now: time.Now(), field: desk.Input(), filter: -1, readers: newReaders()}
	p.field.CharLimit = 200
	for n, name := range channels {
		p.feeds[n] = desk.Feed{Slot: n, Name: name, State: desk.FeedCold}
	}
	if demo {
		p.examples()
	}
	return p
}
func (p *picker) Init() tea.Cmd {
	if p.demo {
		return nil
	}
	jobs := []tea.Cmd{p.rail.Init(), tickHome()}
	for n := range channels {
		jobs = append(jobs, p.request(n, true))
	}
	return tea.Batch(jobs...)
}
func (p *picker) tag() tea.Cmd {
	if !p.focus || p.row >= len(p.visible) {
		p.notice = "N 选择通知，再按 Ctrl+T 添加待办"
		return nil
	}
	if p.rail.Board == nil {
		p.notice = "Todoist 未连接"
		return nil
	}
	if p.rail.Busy || p.tagging {
		p.notice = "Todoist 正在同步，请稍后再试"
		return nil
	}
	a, b := p.visible[p.row], p.rail.Board
	p.tagging = true
	p.rail.Busy = true
	p.notice = "正在添加待办…"
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(context.Background(), 35*time.Second)
		defer stop()
		state, e := b.Add(ctx, a.Body, a.Source)
		return tagged{state, e}
	}
}
func (p *picker) launch(i int) tea.Cmd {
	if p.opening || i < 0 || i >= len(apps) {
		return nil
	}
	if p.tagging {
		p.notice = "等待 Todoist 确认后再切换"
		return nil
	}
	if p.demo && (i == 0 || i == 3) {
		p.notice = "DEMO · 邮件和 VPN 仅在正式主页启动"
		return nil
	}
	// Keep the dashboard and its filters in memory. The original launcher
	// handles missing clients and the VPN's machine-specific core mapping.
	if p.clientDir != "" && i != 3 {
		exe := filepath.Join(p.clientDir, apps[i].name+".exe")
		if i == 0 {
			exe = filepath.Join(filepath.Dir(p.clientDir), "X_mail", "X_mail.exe")
		}
		if file, e := os.Stat(exe); e == nil && file.Mode().IsRegular() {
			var args []string
			if p.demo {
				args = append(args, "--demo")
			}
			p.index = i
			return p.runClient(exe, args, false)
		}
	}
	p.choice = i + 1
	return tea.Quit
}
func (p *picker) openSource() tea.Cmd {
	if !p.focus || p.row >= len(p.visible) || p.tagging {
		return nil
	}
	a := p.visible[p.row]
	if a.Slot == 0 {
		return p.launch(0)
	}
	exe, e := os.Executable()
	if e != nil {
		p.notice = "找不到 x_chat"
		return nil
	}
	args := []string{"--from-home", strconv.Itoa(a.Slot), a.Source.Key()}
	if p.demo {
		args = []string{"--demo", "-w", strconv.Itoa(a.Slot)}
	}
	if !p.color {
		args = append(args, "--no-color")
	}
	return p.runClient(filepath.Join(filepath.Dir(exe), "x_chat.exe"), args, false)
}
func (p *picker) renewWeChat() tea.Cmd {
	if p.demo || p.tagging || p.opening {
		return nil
	}
	exe, e := os.Executable()
	if e != nil {
		p.notice = "找不到 x_chat"
		return nil
	}
	return p.runClient(filepath.Join(filepath.Dir(exe), "x_chat.exe"), []string{"pair"}, true)
}
func (p *picker) runClient(exe string, args []string, renewal bool) tea.Cmd {
	c := exec.Command(exe, args...)
	c.Env = append(os.Environ(), "X_WORK_PICKER=1")
	if !p.color {
		c.Env = append(c.Env, "NO_COLOR=1")
	}
	p.opening = true
	// Request cancellation immediately, but reap children off the UI path.
	old := p.readers
	old.stop()
	p.draining.Go(old.close)
	return tea.ExecProcess(c, func(e error) tea.Msg { return resumed{e, renewal} })
}
func (p *picker) changeFilter(step int) {
	// All, chat, mail, workspace 1…5. Keep the same chronology throughout.
	slots := [8]int{-1, -2, 0, 1, 2, 3, 4, 5}
	for i, v := range slots {
		if v == p.filter {
			p.filter = slots[(i+step+len(slots))%len(slots)]
			break
		}
	}
	p.focus = true
	p.detail = false
	p.row = 0
	p.rebuild()
	p.row = 0
}
func (p *picker) move(step int) {
	if !p.focus {
		p.index = (p.index + len(apps) + step%len(apps)) % len(apps)
		return
	}
	if p.detail {
		p.offset = max(0, p.offset+step)
		return
	}
	p.row = min(max(0, p.row+step), max(0, len(p.visible)-1))
}
func (p *picker) updateSearch(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc":
			p.editing = false
			p.field.SetValue(p.query)
			return nil
		case "enter":
			p.editing = false
			p.query = todo.Clean(p.field.Value())
			p.rebuild()
			p.row = 0
			return nil
		}
	}
	var cmd tea.Cmd
	p.field, cmd = p.field.Update(msg)
	return cmd
}
func (p *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if c, ok := p.rail.Handle(msg); ok {
		return p, c
	}
	if !p.opening && p.rail.TaskInput(msg, p.width, p.height, nil) {
		return p, nil
	}
	switch x := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = max(1, x.Width)
		p.height = max(1, x.Height)
	case homeTick:
		p.now = time.Time(x)
		p.rebuild()
		if p.opening {
			return p, tickHome()
		}
		return p, tea.Batch(tickHome(), p.refresh(false))
	case feedResult:
		if !p.opening && x.source == p.readers {
			return p, p.accept(x)
		}
	case tagged:
		p.tagging = false
		p.rail.Busy = false
		if x.err != nil {
			p.notice = "Todoist · " + todo.Clean(x.err.Error())
		} else {
			p.rail.State = x.snapshot
			p.notice = "✓ 已关联到 Todoist"
		}
	case resumed:
		p.opening = false
		p.readers = newReaders()
		p.busy = [desk.FeedSlots]bool{}
		p.detail = false
		p.focus = false
		p.offset = 0
		if x.err != nil {
			p.notice = "会话已变化或不可用，请刷新"
		} else {
			p.notice = "已返回首页"
		}
		p.now = time.Now()
		if x.renewal {
			if x.err != nil {
				p.notice = "登录未完成 · 继续使用本机缓存"
			} else {
				p.notice = "已返回首页 · 刷新聊天工作区"
				for i := 1; i < len(p.next); i++ {
					p.next[i] = time.Time{}
				}
			}
		}
		p.rebuild()
		var jobs []tea.Cmd
		jobs = append(jobs, p.rail.Refresh(false))
		for i := range p.feeds {
			if p.feeds[i].AsOf == 0 && p.feeds[i].State == desk.FeedCold {
				jobs = append(jobs, p.request(i, true))
			}
		}
		return p, tea.Batch(append(jobs, p.refresh(false))...)
	case tea.MouseWheelMsg:
		if x.Button == tea.MouseWheelUp {
			p.move(-1)
		} else if x.Button == tea.MouseWheelDown {
			p.move(1)
		}
	case tea.KeyPressMsg:
		key := x.String()
		if key == "ctrl+c" || key == "ctrl+q" {
			return p, tea.Quit
		}
		if p.editing {
			return p, p.updateSearch(msg)
		}
		p.notice = ""
		switch strings.ToLower(key) {
		case "esc":
			switch {
			case p.detail:
				p.detail = false
				p.offset = 0
			case p.query != "" || p.filter != -1:
				p.query = ""
				p.field.Reset()
				p.filter = -1
				p.rebuild()
			case p.focus:
				p.focus = false
				p.row = 0
			default:
				return p, tea.Quit
			}
		case "q":
			return p, tea.Quit
		case "tab", "shift+tab", "n":
			p.focus = !p.focus || key == "n"
			p.detail = false
			p.offset = 0
		case "up", "k":
			p.move(-1)
		case "down", "j":
			p.move(1)
		case "pgup", "pgdown":
			step := max(1, p.height/3)
			if key == "pgup" {
				step = -step
			}
			p.move(step)
		case "home":
			p.row = 0
			p.offset = 0
		case "end":
			p.row = max(0, len(p.visible)-1)
		case "right", "]":
			p.changeFilter(1)
		case "left", "[":
			p.changeFilter(-1)
		case "/":
			p.focus = true
			p.detail = false
			p.editing = true
			p.field.SetValue(p.query)
			p.field.CursorEnd()
			return p, p.field.Focus()
		case "enter":
			if !p.focus {
				return p, p.launch(p.index)
			}
			if p.row < len(p.visible) {
				p.detail = !p.detail
				p.offset = 0
			}
		case "l":
			return p, p.renewWeChat()
		case "o":
			return p, p.openSource()
		case "ctrl+t", "+":
			return p, p.tag()
		case "r":
			p.notice = "正在刷新 24h · 保留当前选择"
			if p.demo {
				p.notice = "DEMO · 本机示例"
			}
			return p, tea.Batch(p.rail.Refresh(true), p.refresh(true))
		default:
			for i, a := range apps {
				if strings.EqualFold(x.String(), a.key) {
					return p, p.launch(i)
				}
			}
		}
	default:
		if p.editing {
			return p, p.updateSearch(msg)
		}
	}
	return p, nil
}
func showPicker(demo, color bool) error {
	p := newHome(demo, color)
	if path, err := os.Executable(); err == nil && strings.EqualFold(filepath.Base(path), "x_todo.exe") {
		p.clientDir = filepath.Dir(path)
	}
	_, err := tea.NewProgram(p, tea.WithColorProfile(desk.Profile(color))).Run()
	p.readers.close()
	p.draining.Wait()
	if err != nil {
		return fmt.Errorf("home: %w", err)
	}
	if p.choice > 0 {
		os.Exit(10 + p.choice)
	}
	return nil
}
