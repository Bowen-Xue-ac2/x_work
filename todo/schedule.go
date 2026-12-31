package todo

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Due struct {
	Date      string `json:"date"`
	Datetime  string `json:"datetime,omitempty"`
	Timezone  string `json:"timezone,omitempty"`
	Recurring bool   `json:"is_recurring"`
	Rule      string `json:"string,omitempty"`
}
type Duration struct {
	Amount int    `json:"amount"`
	Unit   string `json:"unit"`
}
type Deadline struct {
	Date string `json:"date"`
}

// Todoist returns all-day dates, floating wall times and fixed instants.
// Never convert an all-day date or a floating time through UTC.
func (t Task) When() string {
	if t.Due == nil {
		return ""
	}
	d := t.Due.Date
	if t.Due.Datetime != "" {
		d = t.Due.Datetime
	}
	if x, err := time.Parse(time.RFC3339Nano, d); err == nil {
		return x.Local().Format("2006-01-02 15:04")
	}
	if x, err := time.Parse("2006-01-02T15:04:05", d); err == nil {
		return x.Format("2006-01-02 15:04")
	}
	return strings.Replace(Clean(d), "T", " ", 1)
}
func (t Task) Timing() string {
	var parts []string
	if when := t.When(); when != "" {
		parts = append(parts, when)
	}
	if t.Due != nil && t.Due.Recurring {
		parts = append(parts, "↻ "+Clean(t.Due.Rule))
	}
	if v := t.Duration; v != nil {
		unit := "分钟"
		if v.Unit == "day" {
			unit = "天"
		}
		parts = append(parts, fmt.Sprintf("%d %s", v.Amount, unit))
	}
	if t.Deadline != nil {
		parts = append(parts, "截止 "+Clean(t.Deadline.Date))
	}
	return strings.Join(parts, " · ")
}

func IsScheduleCommand(v string) bool {
	switch v {
	case "time", "due", "duration", "deadline", "repeat":
		return true
	}
	return false
}

type schedule map[string]string

// A title ends at the first schedule flag. Keep normal words like "time" in
// titles and accept both shell-quoted and interactive multiword expressions.
func splitSchedule(args []string) (string, schedule, error) {
	opts := schedule{}
	var title []string
	key := ""
	for _, word := range args {
		if strings.HasPrefix(word, "--") {
			name, val, _ := strings.Cut(strings.TrimPrefix(word, "--"), "=")
			if !IsScheduleCommand(name) {
				return "", nil, fmt.Errorf("未知时间选项 %s", Clean(name))
			}
			if _, ok := opts[name]; ok {
				return "", nil, fmt.Errorf("重复选项 --%s", name)
			}
			key = name
			opts[key] = val
		} else if key == "" {
			title = append(title, word)
		} else {
			opts[key] = strings.TrimSpace(opts[key] + " " + word)
		}
	}
	for k, v := range opts {
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[0] == v[len(v)-1] {
			v = strings.TrimSpace(v[1 : len(v)-1])
		}
		if v == "" {
			return "", nil, fmt.Errorf("请提供 --%s 的值", k)
		}
		opts[k] = v
	}
	return strings.Join(title, " "), opts, nil
}

func dayValue(s string, now time.Time) (string, error) {
	switch strings.ToLower(s) {
	case "today", "今天":
		return now.Format(time.DateOnly), nil
	case "tomorrow", "明天":
		return now.AddDate(0, 0, 1).Format(time.DateOnly), nil
	case "后天":
		return now.AddDate(0, 0, 2).Format(time.DateOnly), nil
	}
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return "", errors.New("日期用 YYYY-MM-DD、今天或明天")
	}
	return s, nil
}

func durationValue(s string) (*Duration, error) {
	bad := errors.New("时长用 30m、1h30m 或 1d，必须为正整数分钟或天")
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.HasSuffix(s, "d") {
		days, err := strconv.ParseInt(strings.TrimSuffix(s, "d"), 10, 32)
		if err != nil || days <= 0 {
			return nil, bad
		}
		return &Duration{int(days), "day"}, nil
	}
	if _, err := strconv.Atoi(s); err == nil {
		s += "m"
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 || d%time.Minute != 0 || d/time.Minute > 2147483647 {
		return nil, bad
	}
	return &Duration{int(d / time.Minute), "minute"}, nil
}

func (o schedule) plan(t Task, now time.Time) (Task, map[string]any, error) {
	fields := map[string]any{}
	if due, clock, rule := o["due"], o["time"], o["repeat"]; due != "" || clock != "" || rule != "" {
		switch {
		case rule != "":
			if due != "" || clock != "" {
				return t, nil, errors.New("把时间写在重复规则中，例如 repeat T01 every weekday at 09:00")
			}
			if !strings.HasPrefix(strings.ToLower(rule), "every ") && !strings.HasPrefix(strings.ToLower(rule), "every! ") {
				return t, nil, errors.New("重复规则示例：every Monday at 09:00")
			}
			fields["due_string"], fields["due_lang"] = rule, "en"
			t.Due = &Due{Recurring: true, Rule: rule}
		case due == "clear" && clock == "":
			fields["due_string"], fields["due_lang"] = "no date", "en"
			t.Due = nil
		case t.Due != nil && t.Due.Recurring:
			return t, nil, errors.New("重复任务请用 repeat 重设完整规则，或用 due clear 清除计划和重复")
		default:
			if due == "" && clock != "clear" && (strings.Contains(clock, " ") || strings.Contains(clock, "T")) {
				due, clock = clock, ""
			}
			if len(due) > 10 && due[10] == 'T' {
				due = due[:10] + " " + due[11:]
			}
			parts := strings.Fields(due)
			if len(parts) > 2 || len(parts) == 2 && clock != "" {
				return t, nil, errors.New("计划时间示例：due T01 明天 14:30")
			}
			day := ""
			if len(parts) > 0 {
				day = parts[0]
			}
			if len(parts) == 2 {
				clock = parts[1]
			}
			if strings.Contains(day, ":") && clock == "" {
				clock, day = day, ""
			}
			if day == "" {
				day = "today"
				if when := t.When(); len(when) >= 10 {
					day = when[:10]
				} else if clock == "clear" {
					return t, nil, errors.New("任务没有计划时间")
				}
			}
			date, err := dayValue(day, now)
			if err != nil {
				return t, nil, err
			}
			if clock == "" || clock == "clear" {
				fields["due_date"] = date
				t.Due = &Due{Date: date}
			} else {
				stamp, err := time.ParseInLocation("2006-01-02 15:04", date+" "+clock, now.Location())
				if err != nil || stamp.Format("2006-01-02 15:04") != date+" "+clock {
					return t, nil, errors.New("请输入有效的本地 24 小时时间，例如 09:30")
				}
				utc := stamp.UTC().Format(time.RFC3339)
				fields["due_datetime"] = utc
				t.Due = &Due{Date: utc}
			}
		}
	}
	if raw := o["deadline"]; raw != "" {
		if raw == "clear" {
			fields["deadline_date"] = nil
			t.Deadline = nil
		} else {
			day, err := dayValue(raw, now)
			if err != nil {
				return t, nil, err
			}
			fields["deadline_date"] = day
			t.Deadline = &Deadline{Date: day}
		}
	}
	if raw := o["duration"]; raw != "" {
		if raw == "clear" {
			fields["duration"], fields["duration_unit"] = nil, nil
			t.Duration = nil
		} else {
			length, err := durationValue(raw)
			if err != nil {
				return t, nil, err
			}
			t.Duration = length
			fields["duration"], fields["duration_unit"] = length.Amount, length.Unit
		}
	}
	return t, fields, nil
}
