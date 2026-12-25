package main

import (
	"bufio"
	"bytes"
	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"strings"
	"testing"
)

type mockInput struct{ bytes.Buffer }

func (*mockInput) Close() error { return nil }
func TestCloudWriteRetention(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var buf mockInput
	h := host{mode: "x_cal", input: &buf, output: bufio.NewReader(strings.NewReader("{\"error\":\"timeout\"}\n{\"text\":\"OK\"}\n"))}
	if err := h.ask(nil, "add today 14:00 +30m Review"); err == nil || !strings.Contains(err.Error(), "drafts show") {
		t.Fatal(err)
	}
	if err := h.ask(nil, "add tomorrow 14:00 +30m Other"); err != nil {
		t.Fatal(err)
	}
	s, _ := drafts.Local()
	rows, err := s.List("cal", "")
	if err != nil || len(rows) != 1 {
		t.Fatal("saved successful request", err)
	}
	doc, err := s.Load(rows[0].ID)
	if err != nil || !strings.Contains(string(doc.Body), "Review") {
		t.Fatal("lost input", err)
	}
	if _, err = s.Load("../test"); err == nil {
		t.Fatal("bad id")
	}
	for _, line := range []string{"login --apply", "call tool @file.json --apply", "add today all exercise --dry-run", "share 1 --apply", "home"} {
		if cmd, _ := h.writeText(nil, line); cmd != "" {
			t.Fatal("unexpected private checkpoint", line)
		}
	}
	h.mode = "x_drive"
	if cmd, _ := h.writeText([]string{"-w", "1", "mkdir", "Test"}, ""); cmd != "mkdir" {
		t.Fatal("missing mkdir")
	}

}
