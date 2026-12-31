package todo

import (
	"fmt"
	"strconv"
	"strings"
)

// The T prefix distinguishes task numbers from a client's source row numbers.
func TaskRef(s string) bool {
	if len(s) < 2 || (s[0] != 'T' && s[0] != 't') {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func DetailRef(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch strings.ToLower(args[0]) {
	case "show", "view", "open", "read", "detail":
		if len(args) == 2 {
			return args[1], true
		}
		return "", true
	}
	if TaskRef(args[0]) {
		if len(args) == 1 {
			return args[0], true
		}
		return "", true
	}
	return "", false
}

func (s Snapshot) Detail(ref string) (string, error) {
	t, err := s.Pick(ref)
	if err != nil {
		return "", err
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(ref), "T"))
	var out strings.Builder
	fmt.Fprintf(&out, "  ◆  Todoist · T%02d · %s\n\n  %s\n", n, s.Source(t), Clean(t.Title))
	if t.Due != nil {
		out.WriteString("\n  计划  " + t.When())
		if t.Due.Recurring {
			out.WriteString(" · 重复 " + Clean(t.Due.Rule))
		}
	}
	if v := t.Duration; v != nil {
		unit := "分钟"
		if v.Unit == "day" {
			unit = "天"
		}
		fmt.Fprintf(&out, "\n  时长  %d %s", v.Amount, unit)
	}
	if t.Deadline != nil {
		out.WriteString("\n  截止  " + Clean(t.Deadline.Date))
	}
	if t.Priority >= 1 && t.Priority <= 4 {
		fmt.Fprintf(&out, "\n  优先级  P%d", 5-t.Priority)
	}
	if len(t.Labels) > 0 {
		out.WriteString("\n  标签  " + Clean(strings.Join(t.Labels, " · ")))
	}
	if src, ok := s.Sources[t.ID]; ok {
		for _, v := range []struct{ name, value string }{{"工作区", src.Space}, {"位置", src.Peer}, {"来源", src.URL}} {
			if v.value != "" {
				out.WriteString("\n  " + v.name + "  " + Clean(v.value))
			}
		}
	}
	if strings.TrimSpace(t.Description) != "" {
		out.WriteString("\n\n  描述\n")
		for _, line := range strings.Split(t.Description, "\n") {
			out.WriteString("  " + Clean(line) + "\n")
		}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func (s Snapshot) selectDetail(ref string) (Snapshot, error) {
	t, err := s.Pick(ref)
	if err != nil {
		return s, err
	}
	text, err := s.Detail(ref)
	if err != nil {
		return s, err
	}
	s.detail = text
	s.Items = []Task{t}
	return s, nil
}
