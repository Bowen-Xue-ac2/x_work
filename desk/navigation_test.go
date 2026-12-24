package desk

import (
	"fmt"
	"testing"
)

func TestNavigation(t *testing.T) {
	for line, want := range map[string]Route{"cd": Parent, "cd ..": Parent, "CD  HOME": Home, ":cd home": Home, "cd folder": Stay, "send cd home": Stay, "cd ./home": Stay, "cd home\nmore": Stay, "cd home now": Stay} {
		if Navigate(line) != want {
			t.Fatal(line)
		}
	}
}

func TestHomeLoadPreservesInputAndDoesNotOverwriteNewCommand(t *testing.T) {
	s := NewShell(true, false)
	s.Prompt = func() string { return "client" }
	s.Done = func(string) bool { return false }
	s.Execute = func(line string) error { fmt.Fprint(&s.Capture, line); return nil }
	s.Load = func() func() { return func() { fmt.Fprint(&s.Capture, "profile") } }
	s.input.SetValue("repo")
	s.Update(loaded{s.Load()})
	if s.screen != "profile" || s.input.Value() != "repo" {
		t.Fatal("replaced input or lost home")
	}
	s.Load = func() func() { return func() { t.Fatal("late load replaced command") } }
	old := loaded{s.Load()}
	task := s.submit("repo")
	s.Update(old)
	s.Update(task())
	s.Update(old)
	if s.screen != "repo" {
		t.Fatal(s.screen)
	}
}
func TestBackRestoresSelectionWithoutReplay(t *testing.T) {
	p := NewShell(true, false)
	calls := 0
	page := "list"
	p.screen = "list"
	p.Prompt = func() string { return page }
	p.Bookmark = func(string) func() bool { saved := page; return func() bool { page = saved; return true } }
	p.Done = func(line string) bool { return line == "exit" }
	p.Execute = func(line string) error { calls++; page = line; fmt.Fprint(&p.Capture, page); return nil }
	for _, line := range []string{"repo", "details"} {
		cb := p.submit(line)
		p.Update(cb())
	}
	for _, want := range []string{"repo", "list"} {
		if p.submit("cd ..") != nil || p.screen != want || page != want || calls != 2 {
			t.Fatalf("bad back %s %s", page, p.screen)
		}
	}
	p.Done = func(string) bool { return false }
	if p.submit("cd home") != nil || p.home {
		t.Fatal("lost unsaved work")
	}
	p.Done = func(line string) bool { return line == "exit" }
	if p.submit("cd") == nil || !p.home {
		t.Fatal("root")
	}
}
