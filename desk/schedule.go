package desk

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/todo"
)

// TaskTimeResult lets a host repaint a task list underneath the pane.
type TaskTimeResult struct {
	pane  *taskPane
	id    string
	state todo.Snapshot
	err   error
}

func (r *Rail) scheduleInput() (tea.Cmd, bool) {
	p := r.pane
	words := strings.Fields(p.input)
	if len(words) > 0 && words[0] == "todo" {
		words = words[1:]
	}
	if len(words) == 0 || !todo.IsScheduleCommand(words[0]) {
		return nil, false
	}
	if p.saving {
		return nil, true
	}
	if r.Board == nil || r.Offline && !r.demo {
		p.alert = "待办离线，未修改"
		return nil, true
	}
	if r.Busy {
		p.alert = "正在同步，稍后按 Enter 保存"
		return nil, true
	}
	if p.index < 0 || p.index >= len(p.seen.Items) {
		p.alert = "请先选择待办"
		return nil, true
	}
	ref := fmt.Sprintf("T%02d", p.index+1)
	if len(words) > 1 && todo.TaskRef(words[1]) {
		item, err := p.seen.Pick(words[1])
		if err != nil || item.ID != p.seen.Items[p.index].ID {
			p.alert = "请先选中目标任务 " + words[1]
			return nil, true
		}
		words = append(words[:1], words[2:]...)
	}
	args := append([]string{words[0], ref}, words[1:]...)
	board, seen, id := r.Board, p.seen, p.seen.Items[p.index].ID
	p.alert = "正在保存 " + ref + "…"
	p.saving, r.Busy = true, true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		state, err := board.Execute(ctx, seen, args, nil)
		return TaskTimeResult{p, id, state, err}
	}, true
}

func (r *Rail) finishSchedule(v TaskTimeResult) {
	r.Busy = false
	p := v.pane
	p.saving = false
	if v.err != nil {
		p.alert = todo.Clean(v.err.Error())
		if p != r.pane {
			r.Alert = p.alert
		}
		return
	}
	r.State, r.Alert = v.state, ""
	if p != r.pane {
		return
	}
	p.seen = v.state
	p.input, p.scroll = "", 0
	for i, item := range v.state.Items {
		if item.ID == v.id {
			p.index = i
			when := item.Timing()
			if when == "" {
				when = "无时间设置"
			}
			p.alert = fmt.Sprintf("已保存 T%02d · %s · Esc 返回", i+1, when)
			return
		}
	}
}
