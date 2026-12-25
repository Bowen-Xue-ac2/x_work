package desk

import (
	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"strings"
	"testing"
)

func TestTodoListAndSelection(t *testing.T) {
	s := NewShell(true, false)
	s.ShowTasks(s.Rail.State)
	s.screen = s.Capture.String()
	s.Rail.State = todo.Snapshot{}
	if s.submit("open 2") != nil || !strings.Contains(s.View().Content, "Confirm release checklist") {
		t.Fatal("stale task numbers")
	}
	s.Rail.CloseTasks()
	if s.Rail.TaskCommand("cd 2", s.Rail.State, true) {
		t.Fatal("swallowed workspace switch")
	}
}
func TestTasksRail(t *testing.T) {
	r := NewRail(true, false)
	seen := r.State
	if r.TaskCommand("todo 1", seen, false) || !r.TaskCommand("todo T01", seen, false) {
		t.Fatal("command conflict")
	}
	r.State = todo.Snapshot{}
	v, ok := r.TaskView(72, 18, false)
	if !ok || !strings.Contains(v.Content, "Review launch notes") || strings.Contains(v.Content, "\x1b") {
		t.Fatal(v.Content)
	}
	r.TaskInput(tea.KeyPressMsg{Code: tea.KeyEscape}, 72, 18, nil)
	r.TaskInput(tea.MouseClickMsg{Button: tea.MouseLeft, X: 65, Y: 5}, 72, 18, &seen)
	v, _ = r.TaskView(72, 18, false)
	if !strings.Contains(v.Content, "Confirm release") {
		t.Fatal(v.Content)
	}
	r.TaskInput(tea.KeyPressMsg{Code: tea.KeyEscape}, 72, 18, nil)
	if r.pane != nil {
		t.Fatal("still in pane")
	}
}
func TestTasksPicker(t *testing.T) {
	s := NewShell(true, false)
	s.input.SetValue("pending text")
	for _, key := range []rune{tea.KeyF8, tea.KeyDown, tea.KeyEnter} {
		s.Update(tea.KeyPressMsg{Code: key})
	}
	if !strings.Contains(s.View().Content, "T02") || !s.Rail.pane.detail {
		t.Fatal("task 2")
	}
	for range 2 {
		s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	if s.Rail.pane != nil || s.input.Value() != "pending text" {
		t.Fatal("input lost")
	}
}
