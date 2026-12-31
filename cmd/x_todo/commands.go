package main

import (
	"context"
	"crypto/sha256"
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

const usage = `x_work todo / x_todo   [--demo] [--json]
  list · open T01 · sync · done T01 · undo · status · login
  add 交报告 --due 明天 09:30 --duration 45m --deadline 后天
  time T01 14:30          保留已有日期，无日期时用今天
  due T01 2027-01-08 09:00   本地时间，可用 today / tomorrow / 今天 / 明天 / 后天
  due T01 2027-01-08         设为全天
  duration T01 1h30m      支持分钟、小时、天
  deadline T01 2027-01-10    单独设置硬截止日期
  repeat T01 every Monday at 09:00   由 Todoist 解析英文重复规则
  time T01 clear          去掉钟点，保留日期
  due T01 clear           清除计划和重复
  duration T01 clear · deadline T01 clear
  F8 → 选中任务 → e → 输入时间 → Enter 保存 · Esc 取消
  任务改期后可能重新排序，请使用新编号`

// The external VPN panel has its own process and may still be displaying an
// older numbered page. Bind edits to the exact item and schedule it showed.
func panelKey(t todo.Task) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(t.ID+"\x00"+t.Timing())))
}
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
			if todo.IsScheduleCommand(strings.TrimSpace(prefix)) {
				for i := range s.Rail.State.Items {
					ref := fmt.Sprintf("T%02d", i+1)
					if strings.HasPrefix(ref, strings.ToUpper(word)) {
						choices = append(choices, ref)
					}
				}
				return choices
			}
			for _, v := range []string{"list", "open T", "sync", "add ", "done T", "time ", "due ", "duration ", "deadline ", "repeat ", "undo", "quit"} {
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
		fmt.Fprintln(&s.Capture, "  F8 → e 设置时间    time T01 14:30    open T01    help    quit")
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
	if len(args) >= 5 && args[0] == "panel" && args[1] == "time" {
		task, err := s.Pick(args[2])
		if err != nil || args[3] != panelKey(task) {
			return fmt.Errorf("待办已变化，请刷新后重选")
		}
		fields := strings.Fields(strings.Join(args[4:], " "))
		if len(fields) == 0 {
			return fmt.Errorf("请输入时间")
		}
		_, e = b.Execute(ctx, s, append([]string{"time", args[2]}, fields...), nil)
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
				row["key"] = panelKey(t)
				row["detail"], _ = s.Detail(fmt.Sprint(i + 1))
			}
			if t.Timing() != "" {
				row["due"] = t.Timing()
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
