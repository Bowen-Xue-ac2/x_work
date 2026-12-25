package todo

import (
	"strings"
	"testing"
)

func TestDetailReadOnly(t *testing.T) {
	b := Demo()
	s, _ := b.Read()
	s.Items[0].Title = "full title"
	s.Items[0].Description = "line one\nline two\x1b[2J"
	s.Items[0].Priority = 4
	for _, cmd := range []string{"T01", "open 1", "show t1", "read T1", "open T99", "T01 title"} {
		got, e := b.Execute(t.Context(), s, strings.Fields(cmd), func(string) (string, Origin, error) { t.Fatal("tag called"); return "", Origin{}, nil })
		if cmd == "open T99" || cmd == "T01 title" {
			if e == nil {
				t.Fatal(cmd)
			}
			continue
		}
		if e != nil || len(got.Items) != 1 || !strings.Contains(got.List(), "line one\n  line two") || !strings.Contains(got.List(), "P1") || strings.Contains(got.List(), "\x1b") {
			t.Fatal(got.List(), e)
		}
	}
	if len(s.Items) != 2 || s.detail != "" {
		t.Fatal("changed rail")
	}
}
