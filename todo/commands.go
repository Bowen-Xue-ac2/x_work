package todo

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Execute resolves task numbers against the displayed snapshot, even if a
// different X_WORK client has since refreshed the shared cache.
func (b *Board) Execute(ctx context.Context, seen Snapshot, args []string, tag func(string) (string, Origin, error)) (Snapshot, error) {
	if ref, ok := DetailRef(args); ok {
		return seen.selectDetail(ref)
	}
	if b == nil {
		return seen, ErrLogin
	}
	if len(args) == 0 || args[0] == "ls" || args[0] == "list" || args[0] == "sync" || args[0] == "refresh" {
		return b.Sync(ctx, len(args) > 0 && (args[0] == "sync" || args[0] == "refresh"))
	}
	switch args[0] {
	case "done", "close":
		if len(args) != 2 {
			return seen, errors.New("todo done T01")
		}
		t, err := seen.Pick(args[1])
		if err != nil {
			return seen, err
		}
		return b.Complete(ctx, t.ID, false)
	case "undo", "reopen":
		if len(args) != 1 {
			return seen, errors.New("todo undo 只恢复上次完成的待办")
		}
		return b.Complete(ctx, seen.LastClosed, true)
	case "add":
		if len(args) < 2 {
			return seen, errors.New("todo add TITLE")
		}
		return b.Add(ctx, strings.Join(args[1:], " "), Origin{})
	default:
		if tag == nil {
			return seen, errors.New("todo [ls | sync | add TITLE | done T01 | undo]")
		}
		title, src, err := tag(args[0])
		if err != nil {
			return seen, err
		}
		if len(args) > 1 {
			title = strings.Join(args[1:], " ")
		}
		return b.Add(ctx, title, src)
	}
}
func (s Snapshot) List() string {
	if s.detail != "" {
		return s.detail
	}
	var out strings.Builder
	fmt.Fprintf(&out, "  ◆  Todoist · %d\n", len(s.Items))
	for i, t := range s.Items {
		when := ""
		if t.Due != nil {
			when = "  " + Clean(t.Due.Date)
		}
		fmt.Fprintf(&out, "  T%02d  %-7s  %s%s\n", i+1, s.Source(t), Clean(t.Title), when)
	}
	if len(s.Items) == 0 {
		out.WriteString("  没有待办\n")
	}
	out.WriteString("  todo T01 详情 · F8 浏览 · todo add TITLE · todo done T01 · todo undo · todo sync")
	return out.String()
}
