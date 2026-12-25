package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"golang.org/x/term"
)

const usage = "x_work todo [list | T01 | open T01 | sync | add TITLE | done T01 | undo | status | login] [--json] [--demo]"

func command(ctx context.Context, args []string) error {
	var filtered []string
	color := os.Getenv("NO_COLOR") == ""
	demo, jsonMode := false, false
	for _, a := range args {
		switch a {
		case "--no-color":
			color = false
		case "--demo":
			demo = true
		case "--json":
			jsonMode = true
		case "--help", "-h":
			fmt.Println(usage)
			return nil
		case "--version", "version":
			fmt.Println("x_todo · X_WORK β")
			return nil
		default:
			filtered = append(filtered, a)
		}
	}
	args = filtered
	tty := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	if len(args) > 0 && args[0] == "picker" {
		if !tty {
			return fmt.Errorf("picker requires an interactive terminal")
		}
		return showPicker(demo, color)
	}
	if len(args) == 0 && tty && !jsonMode {
		s := desk.NewShell(demo, color)
		s.Prompt = func() string { return "x_work / todo" }
		s.Bookmark = func(line string) func() bool {
			if line == "help" {
				return func() bool { return true }
			}
			return nil
		}
		s.Done = func(line string) bool { return slices.Contains([]string{"exit", "quit", "q", "back"}, line) }
		s.Execute = func(line string) error {
			c, stop := context.WithTimeout(context.Background(), 40*time.Second)
			defer stop()
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] == "todo" {
				fields = fields[1:]
			}
			if len(fields) > 0 && fields[0] == "help" {
				fmt.Fprintln(&s.Capture, usage)
				return nil
			}
			return s.Todo(c, fields, nil)
		}
		s.Complete = func(prefix, word string) []string {
			var choices []string
			for _, v := range []string{"list", "open T", "sync", "add ", "done T", "undo", "quit"} {
				if strings.HasPrefix(v, word) {
					choices = append(choices, v)
				}
			}
			return choices
		}
		s.StartAtTop = true
		if s.Rail.Board != nil {
			if state, e := s.Rail.Board.Sync(ctx, false); e == nil {
				s.Rail.State = state
				s.ShowTasks(state)
			} else {
				fmt.Fprintln(&s.Capture, e)
			}
		} else {
			fmt.Fprintln(&s.Capture, todo.ErrLogin)
		}
		fmt.Fprintln(&s.Capture, "  F8 浏览    open T01    add TITLE    done T01    undo    sync    quit")
		return s.Run()
	}
	var b *todo.Board
	if demo {
		b = todo.Demo()
	} else {
		var e error
		b, e = todo.Open()
		if e != nil {
			return e
		}
	}
	s, e := b.Read()
	if e != nil {
		return e
	}
	if len(args) == 1 && args[0] == "panel" || len(args) == 2 && args[0] == "panel" && args[1] == "details" {
		if term.IsTerminal(int(os.Stdout.Fd())) {
			return fmt.Errorf("use x_todo list")
		}
		v, syncErr := b.Sync(ctx, false)
		if syncErr == nil {
			s = v
		}
		out := make([]map[string]string, 0, min(30, len(s.Items)))
		for i, t := range s.Items[:min(30, len(s.Items))] {
			row := map[string]string{"title": todo.Clean(t.Title), "label": s.Source(t)}
			if len(args) == 2 {
				row["detail"], _ = s.Detail(fmt.Sprint(i + 1))
			}
			if t.Due != nil {
				row["due"] = todo.Clean(t.Due.Date)
			}
			out = append(out, row)
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"count": len(s.Items), "local": syncErr != nil, "rows": out})
	}
	if len(args) > 0 && args[0] == "done" && s.Updated.IsZero() {
		return fmt.Errorf("run x_todo list first")
	}
	updated, e := b.Execute(ctx, s, args, nil)
	if e != nil {
		return e
	}
	if jsonMode {
		return json.NewEncoder(os.Stdout).Encode(updated.Items)
	}
	fmt.Println(updated.List())
	return nil
}
