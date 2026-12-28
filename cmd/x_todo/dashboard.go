package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"github.com/charmbracelet/x/ansi"
)

func (p *picker) ink(code, text string) string  { return desk.Paint(p.color, "38;5;"+code, text) }
func (p *picker) bold(code, text string) string { return desk.Paint(p.color, "1;38;5;"+code, text) }
func (p *picker) line(w int) string             { return p.ink("238", strings.Repeat("─", max(0, w))) }
func across(a, b string, w int) string {
	width := ansi.StringWidth(b)
	if w-width < ansi.StringWidth(a)+1 {
		return desk.Fit(a, w)
	}
	return desk.Fit(a, w-width) + b
}

type traffic struct {
	in, out        [24]int
	bySource       [desk.FeedSlots]int
	received, sent int
}

func totals(now time.Time, items []desk.Activity) traffic {
	var t traffic
	for _, a := range items {
		age := now.Unix() - a.When
		if age < 0 || age > 86400 || a.Slot < 0 || a.Slot >= desk.FeedSlots {
			continue
		}
		i := max(0, 23-int(age/3600))
		t.bySource[a.Slot]++
		if a.Outgoing {
			t.sent++
			t.out[i]++
		} else {
			t.received++
			t.in[i]++
		}
	}
	return t
}
func spark(data [24]int, peak int) string {
	var b strings.Builder
	for _, n := range data {
		if n == 0 {
			b.WriteRune('·')
			continue
		}
		b.WriteRune('▁' + rune(min(7, (n*8-1)/max(1, peak))))
	}
	return b.String()
}
func (p *picker) app(i int, wide bool) string {
	a := apps[i]
	mark := "  "
	name := p.bold(a.shade, a.name)
	key := p.ink(a.shade, a.key)
	if !p.focus && i == p.index {
		mark = p.bold("221", "› ")
		name = desk.Paint(p.color, "1;38;5;16;48;5;"+a.shade, " "+a.name+" ")
		if !p.color {
			name = "[" + a.name + "]"
		}
		key = p.bold("221", a.key)
	}
	if wide {
		return desk.Fit(mark+key+"  "+name, 16)
	}
	return desk.Fit(mark+key+" "+name, 14)
}
func (p *picker) top(w int, t traffic) []string {
	wide := w >= 74
	cols, side := 28, 1
	if wide {
		cols, side = 32, 2
	}
	card := func(i int) string { return p.app(i, wide) + p.app(i+4, wide) }
	rows := []string{}
	if w < 31 || p.height < 14 {
		return []string{p.bold("79", " 1–8  Apps  T  Todoist") + p.ink("247", "  ·  "+apps[p.index].name)}
	}
	left := p.bold("79", "  APPS") + p.ink("244", "   ↑ ↓  ") + p.app(len(apps)-1, wide)
	if w < cols+42 {
		rows = append(rows, left)
		for i := range 4 {
			rows = append(rows, card(i))
		}
		if p.height >= 20 {
			rows = append(rows, p.ink("81", fmt.Sprintf("  ↓ %d  ", t.received))+p.ink("114", fmt.Sprintf("↑ %d   ", t.sent))+p.ink("147", spark(t.in, slices.Max(t.in[:]))))
		}
		return rows
	}
	peak := max(slices.Max(t.in[:]), slices.Max(t.out[:]))
	values := []string{
		p.bold("147", "ACTIVITY") + p.ink("245", "  /  24h  ·  每格 1h"),
		p.bold("81", fmt.Sprintf("↓ IN  %5d   ", t.received)) + p.ink("81", spark(t.in, peak)),
		p.bold("114", fmt.Sprintf("↑ OUT %5d   ", t.sent)) + p.ink("114", spark(t.out, peak)),
		p.ink("245", "              −24h     −12h        now"),
		p.ink("248", fmt.Sprintf("Mail %d  ·  Chat %d  ·  Peak %d/h", t.bySource[0], t.sent+t.received-t.bySource[0], peak)),
	}
	for i := 0; i < 5; i++ {
		a := left
		if i > 0 {
			a = card(i - 1)
		}
		rows = append(rows, desk.Fit(a, cols)+p.ink("239", "│")+strings.Repeat(" ", side)+values[i])
	}
	return rows
}
func (p *picker) coverage(n int) string {
	if p.demo {
		return "demo"
	}
	if p.busy[n] {
		return "刷新中"
	}
	switch p.feeds[n].State {
	case desk.FeedLocal:
		return "本机缓存"
	case desk.FeedLive:
		return "已同步"
	case desk.FeedCold:
		return "等待同步"
	case desk.FeedPartial:
		return "部分记录"
	default:
		return "不可用"
	}
}
func (p *picker) sourceBar(w int, t traffic) string {
	var parts []string
	for n, tag := range tags {
		after := ""
		if p.busy[n] {
			after = "·"
		} else {
			switch p.feeds[n].State {
			case desk.FeedPartial:
				after = "!"
			case desk.FeedLocal:
				after = "~"
			case desk.FeedMissing:
				after = "×"
			case desk.FeedCold:
				after = "·"
			}
		}
		label := tag
		if w >= 90 {
			label = ansi.Truncate(p.feeds[n].Name, 11, "…")
		}
		if w >= 47 {
			count := fmt.Sprint(t.bySource[n])
			if p.feeds[n].AsOf == 0 {
				count = "–"
			}
			label += " " + count
		}
		if p.filter == n {
			label = "[" + label + "]"
		}
		parts = append(parts, p.bold(tones[n], label)+p.ink("221", after))
	}
	sep := " "
	if w >= 64 {
		sep = "   "
	}
	return " " + strings.Join(parts, sep)
}
func (p *picker) head(a desk.Activity, selected bool, w int) string {
	n := a.Slot
	when := time.Unix(a.When, 0).Local().Format("15:04")
	marker := "  "
	if selected {
		marker = p.bold("221", "› ")
	}
	dir := p.ink("248", "↓")
	if a.Outgoing {
		dir = p.ink("114", "↑")
	} else if a.Unread {
		dir = p.ink("81", "●")
	}
	name := p.feeds[n].Name
	if w < 55 {
		name = tags[n]
	}
	label := p.bold(tones[n], "["+ansi.Truncate(name, max(6, w/4), "…")+"]")
	room := todo.Clean(a.Room)
	who := todo.Clean(a.From)
	if n == 0 {
		room = who
		who = ""
	}
	if who == room || a.Outgoing {
		who = ""
	}
	main := marker + p.ink("248", when) + " " + dir + " " + label + " " + p.bold("254", ansi.Truncate(room, max(10, w/3), "…"))
	if who != "" {
		main += p.ink("248", "  "+who)
	}
	if n > 0 && (n <= 2 || p.focus) && a.Source.Peer != a.Room {
		main += p.ink("244", "  "+todo.Clean(a.Source.Peer))
	}
	return main
}
func (p *picker) details(a desk.Activity, w, h int) []string {
	prefix := "  "
	dir := "收到"
	if a.Outgoing {
		dir = "发出"
	}
	lines := []string{
		prefix + p.bold(tones[a.Slot], p.feeds[a.Slot].Name) + "  " + p.ink("247", time.Unix(a.When, 0).Local().Format("01/02 15:04:05")+"  ·  "+dir+"  ·  "+p.coverage(a.Slot)),
		prefix + p.bold("255", a.Room) + "   " + p.ink("251", a.From),
	}
	id := "ID  " + a.Source.Peer + "  /  " + a.Source.Item
	if a.Slot == 0 {
		id = "UID  " + a.Source.Item + "  ·  邮件主题预览"
	}
	for _, v := range strings.Split(ansi.Hardwrap(todo.Clean(id), max(w-4, 8), true), "\n") {
		lines = append(lines, prefix+p.ink("246", v))
	}
	lines = append(lines, "")
	for _, v := range strings.Split(ansi.Wordwrap(ansi.Hardwrap(a.Body, max(8, w-4), true), max(8, w-4), ""), "\n") {
		lines = append(lines, prefix+v)
	}
	p.offset = min(p.offset, max(0, len(lines)-h))
	return lines[p.offset:min(len(lines), p.offset+h)]
}
func (p *picker) timeline(w, h int) []string {
	if h <= 0 {
		return nil
	}
	if len(p.visible) == 0 {
		hint := "过去 24 小时暂无匹配消息"
		if p.query == "" {
			for n, f := range p.feeds {
				if p.filter >= 0 && p.filter != n {
					continue
				}
				if p.busy[n] {
					hint = "正在同步消息…"
					break
				}
				if f.State != desk.FeedLive {
					hint = "当前暂无记录，部分来源尚未同步"
				}
			}
		}
		return []string{p.ink("248", "  "+hint)}
	}
	if p.detail {
		return p.details(p.visible[p.row], w, h)
	}
	stride := 2
	if h == 1 {
		stride = 1
	}
	page := max(1, h/stride)
	start := 0
	if p.focus {
		start = max(0, min(p.row-page/2, len(p.visible)-page))
	}
	var lines []string
	for i := start; i < min(len(p.visible), start+page); i++ {
		a := p.visible[i]
		selected := p.focus && p.row == i
		head := p.head(a, selected, w)
		if stride == 1 {
			lines = append(lines, head+"  "+a.Body)
			continue
		}
		tone := "250"
		if selected {
			tone = "231"
		}
		lines = append(lines, head, "    "+p.ink(tone, a.Body))
	}
	return lines
}
func (p *picker) View() tea.View {
	if v, ok := p.rail.TaskView(p.width, p.height, p.color); ok {
		return v
	}
	w, right := desk.Columns(p.width)
	h := p.height
	if w < 28 || h < 9 {
		return desk.Frame("X_WORK β · 1–8  T  Q", nil, 0, w, h)
	}
	t := totals(p.now, p.items)
	title := p.bold("79", " ◆ X_WORK β") + p.ink("248", "  /  Workspaces")
	if p.demo {
		title += p.bold("221", "  DEMO")
	}
	date := p.ink("147", p.now.Local().Format("Mon  01/02")) + p.bold("81", p.now.Local().Format("   15:04 "))
	rows := []string{across(title, date, w)}
	if !p.focus {
		if h >= 18 {
			rows = append(rows, p.line(w))
		}
		rows = append(rows, p.top(w, t)...)
	}
	if right == 0 {
		panel := p.bold("79", fmt.Sprintf(" ✓ Todoist %d", len(p.rail.State.Items)))
		if len(p.rail.State.Items) > 0 {
			panel += "  " + todo.Clean(p.rail.State.Items[0].Title)
		}
		rows = append(rows, panel)
	}
	if h >= 16 {
		rows = append(rows, p.line(w))
	}
	label := "All"
	if p.filter == -2 {
		label = "Chat"
	} else if p.filter >= 0 {
		label = p.feeds[p.filter].Name + " · " + p.coverage(p.filter)
	}
	head := p.bold("81", " ◇ Notifications") + p.ink("248", " · 24h  ") + p.bold("221", fmt.Sprint(len(p.visible))) + "  " + p.ink("219", label)
	if p.query != "" {
		head += "  / " + p.query
	}
	if p.focus && len(p.visible) > 0 {
		head = across(head, p.ink("247", fmt.Sprintf("%d/%d ", p.row+1, len(p.visible))), w)
	}
	rows = append(rows, head)
	if h > 12 || p.focus {
		rows = append(rows, p.sourceBar(w, t))
	}
	if h >= 22 || p.focus {
		rows = append(rows, p.ink("246", " · 刷新中    ! 部分    ~ 缓存    × 不可用    ● 未读"))
	}
	if h >= 20 || p.focus {
		rows = append(rows, p.line(w))
	}
	foot := []string{}
	if p.focus {
		action := " Enter 预览   O 打开   + 待办   / 搜索    [ ] 切换来源"
		if p.detail {
			action = " ↑↓ 阅读   O 打开应用   Ctrl+T 待办   Esc 返回"
		}
		foot = append(foot, p.ink("221", action))
	} else {
		foot = append(foot, p.ink("221", " N 消息   / 搜索   T 待办   R 刷新   Q 退出"))
	}
	if h >= 21 && !p.editing {
		txt := " 1–8 启动   L 登录   Tab 切换   [ ] 筛选来源"
		if p.feeds[3].Login {
			txt = " 微信会话过期 · L → 3 扫码续登   Tab 切换   [ ] 筛选"
		}
		if p.focus {
			txt = " ↑↓ 选择   PgUp PgDn   Tab 应用   R 刷新   Q 退出"
		}
		foot = append(foot, p.ink("247", txt))
	}
	if h < 21 && !p.focus && p.feeds[3].Login {
		foot[0] = p.ink("221", " L→3 微信续登  N 消息  T 待办  R 刷新  Q 退出")
	}
	var cursor *tea.Cursor
	y := h - 1
	if p.editing {
		p.field.Prompt = p.bold("81", " / ")
		p.field.SetWidth(max(8, w-5))
		foot = []string{p.field.View()}
		cursor = p.field.Cursor()
	} else if p.notice != "" {
		foot[len(foot)-1] = p.ink("221", " "+p.notice)
	}
	limit := h - len(foot)
	if len(rows) > limit-1 {
		rows = rows[:max(1, limit-1)]
	}
	rows = append(rows, p.timeline(w, limit-len(rows))...)
	for len(rows) < limit {
		rows = append(rows, "")
	}
	rows = append(rows, foot...)
	for i := range rows {
		rows[i] = desk.Fit(rows[i], w)
	}
	if right > 0 {
		side := p.rail.Rows(right, h, p.color)
		side[h-2] = p.ink("247", "T 打开 Todoist · F8 详情")
		side[h-1] = p.ink("247", "N  选消息   +  加待办")
		for i := range rows {
			rows[i] += " " + p.ink("239", "│") + " " + desk.Fit(side[i], right)
		}
	}
	body := strings.Join(rows, "\n")
	if !p.color {
		body = ansi.Strip(body)
	}
	return desk.Frame(body, cursor, y, w, h)
}
