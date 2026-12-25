package drafts

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEditorRecoveryAndExport(t *testing.T) {
	s := Store{t.TempDir()}
	e := New("notion", "account", "page", "Test")
	e.Base = []byte("before")
	name, err := s.Begin(e, ".md", e.Base)
	if err != nil {
		t.Fatal(err)
	}
	text := []byte("# New markdown\n重写 example\n")
	if err = os.WriteFile(name, text, 0600); err != nil {
		t.Fatal(err)
	}
	reopen := Store{s.Dir}
	found, err := reopen.Load(e.ID)
	if err != nil || !bytes.Equal(text, found.Body) || found.State != "editor" {
		t.Fatal("lost :w")
	}
	if err = s.Finish(e); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("unsealed file remained")
	}
	found, err = reopen.Load(e.ID)
	if err != nil || !bytes.Equal(text, found.Body) || !bytes.Equal(e.Base, found.Base) || found.State != "local" {
		t.Fatal("lost :wq")
	}
	raw, err := os.ReadFile(s.path(e.ID))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && (bytes.Contains(raw, text) || bytes.Contains(raw, []byte(e.ID))) {
		t.Fatal("unprotected data")
	}
	var buf bytes.Buffer
	if err := s.Run(&buf, "notion", "account", []string{"before", e.ID}); err != nil || buf.String() != "before\n" {
		t.Fatal("missing original", err)
	}
	buf.Reset()
	if err := s.Run(&buf, "notion", "other", []string{"show", e.ID}); err == nil || buf.Len() > 0 {
		t.Fatal("wrong user")
	}
	out := filepath.Join(s.Dir, "blog.md")
	if err := s.Run(&buf, "notion", "account", []string{"export", e.ID, out}); err != nil {
		t.Fatal(err)
	}
	if err := s.Run(&buf, "notion", "account", []string{"export", e.ID, out}); err == nil {
		t.Fatal("overwrote export")
	}
	if b, _ := os.ReadFile(out); !bytes.Equal(b, text) {
		t.Fatal("bad export")
	}
	if _, err := s.Load("../" + e.ID); err == nil {
		t.Fatal("invalid ID")
	}
	if err = s.Run(&buf, "notion", "account", nil); err != nil || !strings.Contains(buf.String(), e.ID) {
		t.Fatal("missing listing")
	}
}
func TestWorkingCopySurvivesSaveFailure(t *testing.T) {
	s := Store{t.TempDir()}
	e := New("mail", "test", "42", "test")
	p, err := s.Begin(e, ".md", []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	e.Extra = []byte("not-json")
	if s.Finish(e) == nil {
		t.Fatal("unexpected save")
	}
	if b, _ := os.ReadFile(p); string(b) != "two" {
		t.Fatal("lost working copy")
	}
}
