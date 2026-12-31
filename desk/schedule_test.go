package desk

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTaskTimeEditor(t *testing.T) {
	s := NewShell(true, false)
	s.Update(tea.WindowSizeMsg{Width: 130, Height: 25})
	s.input.SetValue("unsent input")
	key := func(k rune) tea.Cmd { _, cmd := s.Update(tea.KeyPressMsg{Code: k}); return cmd }
	key(tea.KeyF8)
	key(tea.KeyDown)
	key('e')
	key(tea.KeyUp)
	key(tea.KeyRight)
	if s.Rail.pane.index != 1 || s.Rail.pane.input != "time " {
		t.Fatal("moved during time entry")
	}
	key(tea.KeyEsc)
	key(tea.KeyEnter)
	key('e')
	s.Update(tea.PasteMsg{Content: "明天 09:15"})
	if !strings.Contains(s.View().Content, "time 明天 09:15") {
		t.Fatal("time prompt missing", s.View().Content)
	}
	cmd := key(tea.KeyEnter)
	if cmd == nil || key(tea.KeyEnter) != nil {
		t.Fatal("missing or duplicate submission")
	}
	s.Update(cmd())
	p := s.Rail.pane
	if p.index != 0 || !p.detail || p.seen.Items[0].ID != "demo2" || !strings.Contains(s.View().Content, "09:15") {
		t.Fatal(s.View().Content)
	}
	if !strings.Contains(strings.Join(s.Rail.Rows(25, 20, false), "\n"), "09:15") {
		t.Fatal("rail hides clock")
	}
	key('e')
	s.Update(tea.PasteMsg{Content: "10:00"})
	key(tea.KeyEsc)
	if s.Rail.pane == nil || !strings.HasSuffix(p.seen.Items[0].When(), "09:15") {
		t.Fatal("escape saved edit")
	}
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	if s.input.Value() != "unsent input" {
		t.Fatal("input lost")
	}
}

func TestTaskTimeOfflineAndInvalid(t *testing.T) {
	r := NewRail(true, false)
	r.openTasks(r.State, "T01")
	p := r.pane
	p.input = "due 明天 25:00"
	cmd, ok := r.scheduleInput()
	if !ok || cmd == nil {
		t.Fatal("missing edit")
	}
	r.Handle(cmd())
	if p.alert == "" || p.saving || r.Busy || p.seen.Items[0].Due != nil {
		t.Fatal("invalid time accepted")
	}
	p.input = "time T02 14:30"
	if cmd, _ = r.scheduleInput(); cmd != nil {
		t.Fatal("changed another task")
	}
	p.input = "time 14:30"
	r.demo = false
	if cmd, _ = r.scheduleInput(); cmd != nil {
		t.Fatal("offline write")
	}
}
