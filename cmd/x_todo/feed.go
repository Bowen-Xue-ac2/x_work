package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/todo"
)

var channels = [desk.FeedSlots]string{"Mail", "Slack 1", "Slack 2", "WeChat", "Telegram", "WhatsApp"}
var tags = [desk.FeedSlots]string{"Mail", "S1", "S2", "WX", "TG", "WA"}
var tones = [desk.FeedSlots]string{"81", "177", "141", "79", "75", "114"}
var intervals = [desk.FeedSlots]time.Duration{180, 150, 150, 35, 120, 60}

// Every reader is scoped to the visible home. Never launch through cmd or
// run a detached poller. Cancelling the panel closes the child control pipe.
type readers struct {
	slots chan struct{}
	mu    sync.Mutex
	wg    sync.WaitGroup
	ctx   context.Context
	stop  context.CancelFunc
}

func newReaders() *readers {
	ctx, stop := context.WithCancel(context.Background())
	return &readers{ctx: ctx, stop: stop, slots: make(chan struct{}, 2)}
}
func (r *readers) close() {
	r.mu.Lock()
	r.stop()
	r.mu.Unlock()
	r.wg.Wait()
}
func (r *readers) get(n int, cached bool) desk.Feed {
	missing := desk.Feed{Slot: n, Name: channels[n], State: desk.FeedMissing}
	r.mu.Lock()
	if r.ctx.Err() != nil {
		r.mu.Unlock()
		return missing
	}
	r.wg.Add(1)
	r.mu.Unlock()
	defer r.wg.Done()
	// Leave CPU and disk bandwidth for the app the user is opening.
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-r.ctx.Done():
		return missing
	}
	if r.ctx.Err() != nil {
		return missing
	}
	path, err := os.Executable()
	if err != nil {
		return missing
	}
	dir := filepath.Dir(path)
	exe := filepath.Join(dir, "x_chat.exe")
	args := []string{"work-feed"}
	if n == 0 {
		exe = filepath.Join(filepath.Dir(dir), "X_mail", "X_mail.exe")
	} else {
		args = append(args, strconv.Itoa(n))
	}
	args = append(args, "--pipe")
	limit := 75 * time.Second
	if cached {
		args = append(args, "--cached")
		limit = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, exe, args...)
	c.Dir = filepath.Dir(exe)
	hideConsole(c)
	control, e := c.StdinPipe()
	if e != nil {
		return missing
	}
	defer control.Close()
	c.Cancel = func() error { return control.Close() }
	c.WaitDelay = 1800 * time.Millisecond
	b, e := c.Output()
	if e != nil || len(b) > 64<<20 {
		return missing
	}
	defer clear(b)
	var f desk.Feed
	if json.Unmarshal(b, &f) != nil || !f.Valid(n) {
		return missing
	}
	f.Name = todo.Clean(f.Name)
	if f.Name == "" {
		f.Name = channels[n]
	}
	return f
}

type feedResult struct {
	source *readers
	slot   int
	cached bool
	data   desk.Feed
}
type homeTick time.Time

func tickHome() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return homeTick(t) })
}
func (p *picker) request(n int, cache bool) tea.Cmd {
	if p.demo || p.busy[n] {
		return nil
	}
	p.busy[n] = true
	r := p.readers
	return func() tea.Msg { return feedResult{r, n, cache, r.get(n, cache)} }
}
func (p *picker) refresh(force bool) tea.Cmd {
	if p.demo {
		return nil
	}
	var jobs []tea.Cmd
	for n := range channels {
		if force || !p.now.Before(p.next[n]) {
			jobs = append(jobs, p.request(n, false))
		}
	}
	return tea.Batch(jobs...)
}
func (p *picker) accept(v feedResult) tea.Cmd {
	n := v.slot
	p.busy[n] = false
	f := v.data
	if f.State == desk.FeedMissing && p.feeds[n].AsOf != 0 {
		f = p.feeds[n]
		f.State = desk.FeedLocal
	}
	if f.Name == "" {
		f.Name = channels[n]
	}
	p.feeds[n] = f
	p.now = time.Now()
	p.rebuild()
	p.next[n] = time.Unix(f.AsOf, 0).Add(intervals[n] * time.Second)
	if v.cached && (f.AsOf == 0 || !p.now.Before(p.next[n]) || f.State == desk.FeedLocal) {
		p.next[n] = time.Time{}
		return p.request(n, false)
	}
	if !v.cached {
		p.next[n] = p.now.Add(intervals[n] * time.Second)
		if f.State == desk.FeedMissing || f.State == desk.FeedLocal {
			p.next[n] = p.now.Add(2 * time.Minute)
		}
		if f.State == desk.FeedCold {
			p.next[n] = p.now.Add(15 * time.Second)
		}
	}
	return nil
}

func (p *picker) rebuild() {
	keep := ""
	if p.focus && p.row >= 0 && p.row < len(p.visible) {
		keep = p.visible[p.row].Source.Key()
	}
	all := make([][]desk.Activity, 0, len(p.feeds))
	for _, f := range p.feeds {
		all = append(all, f.Items)
	}
	p.items = desk.Window(p.now, all...)
	p.visible = nil
	query := strings.ToLower(strings.TrimSpace(p.query))
	for _, a := range p.items {
		if p.filter >= 0 && a.Slot != p.filter || p.filter == -2 && a.Slot == 0 {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{p.feeds[a.Slot].Name, a.Room, a.From, a.Body, a.Source.Peer}, " ")), query) {
			continue
		}
		if keep != "" && a.Source.Key() == keep {
			p.row = len(p.visible)
			keep = ""
		}
		p.visible = append(p.visible, a)
	}
	if keep != "" {
		p.detail = false
		p.offset = 0
	}
	if !p.focus {
		p.row = 0
	}
	p.row = min(max(0, len(p.visible)-1), max(0, p.row))
}

func (p *picker) examples() {
	names := [6]string{"Mail", "Studio", "Lab", "WeChat", "Telegram", "WhatsApp"}
	rooms := [6]string{"INBOX", "#release", "#design", "小林", "Ari", "Fran"}
	authors := [6]string{"Sam", "@noor", "@lei", "小林", "Ari", "Fran"}
	bodies := [6]string{"Invitation to the release review", "Build finished. Notes are ready.", "可以先看一下新的时间轴。", "文件我已经整理好了。", "The agenda looks good.", "See you at 10 tomorrow."}
	for n, name := range names {
		p.feeds[n] = desk.Feed{Slot: n, State: desk.FeedLive, Name: name, AsOf: p.now.Unix()}
	}
	for i := 0; i < 55; i++ {
		n := i % 6
		app := [6]string{"mail", "slack", "slack", "wechat", "telegram", "whatsapp"}[n]
		minutes := (i*i*5+i*13)%1435 + 1
		a := desk.Activity{Slot: n, When: p.now.Add(-time.Duration(minutes) * time.Minute).Unix(), Room: rooms[n], From: authors[n], Body: bodies[n], Unread: i < 6 && i%4 != 2, Outgoing: i%4 == 2, Source: todo.Origin{App: app, Space: names[n], Peer: fmt.Sprint("demo-", n), Item: fmt.Sprint(i + 1)}}
		p.feeds[n].Items = append(p.feeds[n].Items, a)
	}
	p.rebuild()
}
