package main

import (
	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
	"time"
)

func homeKey(p *picker, r rune) tea.Cmd {
	_, cmd := p.Update(tea.KeyPressMsg{Code: r})
	return cmd
}
func TestHomeLayout(t *testing.T) {
	for _, sz := range [][2]int{{34, 11}, {62, 24}, {80, 18}, {99, 24}, {120, 32}, {178, 48}} {
		for _, color := range []bool{true, false} {
			p := newHome(true, color)
			p.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			for i := 0; i < 3; i++ {
				v := p.View()
				now := ansi.Strip(v.Content)
				if !color && now != v.Content {
					t.Fatal("NO_COLOR")
				}
				rows := strings.Split(v.Content, "\n")
				if len(rows) != sz[1] {
					t.Fatal("rows", sz)
				}
				for j, row := range rows {
					if ansi.StringWidth(row) != sz[0] {
						t.Fatalf("width %v %d %d", sz, j, ansi.StringWidth(row))
					}
				}
				if !strings.Contains(now, "Todoist") || !strings.Contains(now, "Notifications") {
					t.Fatal("missing section", sz)
				}
				if i == 0 && sz[0] >= 110 && (!strings.Contains(now, "ACTIVITY") || !strings.Contains(now, "x_drive") || !strings.Contains(now, "Workspaces")) {
					t.Fatal("apps or chart")
				}
				if i == 0 {
					homeKey(p, 'n')
				} else {
					homeKey(p, tea.KeyEnter)
				}
			}
			p.readers.close()
		}
	}
}
func TestHomeSelectionAndTodo(t *testing.T) {
	p := newHome(true, false)
	defer p.readers.close()
	if p.Init() != nil || len(p.visible) != 55 {
		t.Fatal("demo made external request")
	}
	homeKey(p, 'n')
	homeKey(p, 'j')
	prev := p.visible[p.row]
	a := p.feeds[0].Items[0]
	a.When = p.now.Unix()
	a.Source.Item = "fresh"
	p.feeds[0].Items = append(p.feeds[0].Items, a)
	p.rebuild()
	if p.visible[p.row].Source.Key() != prev.Source.Key() {
		t.Fatal("moved selection")
	}
	for range 2 {
		job := homeKey(p, '+')
		if job == nil {
			t.Fatal("missing add command")
		}
		p.Update(job())
	}
	if len(p.rail.State.Items) != 3 {
		t.Fatal("duplicate task")
	}
	homeKey(p, ']')
	for _, item := range p.visible {
		if item.Slot == 0 {
			t.Fatal("mail in chat")
		}
	}
	homeKey(p, ']')
	for _, item := range p.visible {
		if item.Slot != 0 {
			t.Fatal("chat in mail")
		}
	}
	homeKey(p, tea.KeyEsc)
	homeKey(p, '/')
	p.field.SetValue("小林")
	homeKey(p, tea.KeyEnter)
	if p.query != "小林" || len(p.visible) == 0 || p.visible[0].Slot != 3 {
		t.Fatal("CJK filter")
	}
	homeKey(p, tea.KeyEnter)
	if !p.detail {
		t.Fatal("preview")
	}
	homeKey(p, tea.KeyEsc)
	homeKey(p, '7')
	if p.choice != 7 {
		t.Fatal("client")
	}
	homeKey(p, '8')
	if p.choice != 8 || apps[p.choice-1].name != "x_task" {
		t.Fatal("task manager")
	}
	homeKey(p, 't')
	if p.choice != 9 || apps[p.choice-1].name != "x_todo" {
		t.Fatal("Todoist shortcut")
	}
}

func TestClientSwitchDoesNotWaitForNetworkReader(t *testing.T) {
	p := newHome(true, false)
	r := p.readers
	r.wg.Add(1)
	done := make(chan struct{})
	go func() { p.runClient("x_git.exe", nil, false); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		r.wg.Done()
		t.Fatal("switch blocked on background feed")
	}
	if r.ctx.Err() == nil || !p.opening {
		t.Fatal("old reader still accepts requests")
	}
	r.wg.Done()
	p.draining.Wait()
	p.Update(resumed{})
	defer p.readers.close()
	p.Update(feedResult{source: r, slot: 1, data: desk.Feed{Slot: 1, Name: "expired"}})
	if p.feeds[1].Name == "expired" || p.opening {
		t.Fatal("previous reader replaced dashboard")
	}
}
func TestHomeTraffic(t *testing.T) {
	now := time.Unix(200000, 0)
	t1 := totals(now, []desk.Activity{{When: now.Unix() - 86400}, {When: now.Unix(), Outgoing: true}, {When: now.Unix() - 86401}})
	if t1.in[0] != 1 || t1.out[23] != 1 || t1.bySource[0] != 2 {
		t.Fatal("time bins")
	}
	if len([]rune(spark(t1.out, 1))) != 24 {
		t.Fatal("missing hours")
	}
}
