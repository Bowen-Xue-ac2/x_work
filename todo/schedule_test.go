package todo

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScheduleCalendar(t *testing.T) {
	local := time.FixedZone("UTC+08", 8*3600)
	now := time.Date(2026, 12, 31, 23, 58, 0, 0, local)
	cases := []struct {
		line string
		want map[string]any
	}{
		{"--due 明天 00:15 --duration 1h30m --deadline 后天", map[string]any{"due_datetime": "2026-12-31T16:15:00Z", "duration": 90, "duration_unit": "minute", "deadline_date": "2027-01-02"}},
		{"--due=Today --time 09:30", map[string]any{"due_datetime": "2026-12-31T01:30:00Z"}},
		{"--due 2027-01-03", map[string]any{"due_date": "2027-01-03"}},
		{"--time 08:00", map[string]any{"due_datetime": "2026-12-31T00:00:00Z"}},
		{"--repeat every Monday at 09:00", map[string]any{"due_string": "every Monday at 09:00", "due_lang": "en"}},
		{"--duration 2d", map[string]any{"duration": 2, "duration_unit": "day"}},
		{"--due clear --deadline clear --duration clear", map[string]any{"due_string": "no date", "due_lang": "en", "duration": nil, "duration_unit": nil, "deadline_date": nil}},
	}
	for _, tc := range cases {
		_, opts, e := splitSchedule(strings.Fields(tc.line))
		if e != nil {
			t.Fatal(e)
		}
		_, got, e := opts.plan(Task{}, now)
		if e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: %v %v", tc.line, got, e)
		}
	}
	for _, bad := range []string{"--due 2027-02-29", "--time 24:00", "--time 12:60", "--due tomorrow 10:00 --time 11:00", "--duration -1h", "--duration 0", "--due", "--due today --due tomorrow", "--repeat daily", "--repeat every day --due today", "--dute 2027-01-03"} {
		_, o, e := splitSchedule(strings.Fields(bad))
		if e == nil {
			_, _, e = o.plan(Task{}, now)
		}
		if e == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestScheduleAPIRoundTrip(t *testing.T) {
	posts := 0
	now := time.Date(2027, 1, 8, 9, 30, 0, 0, time.Local)
	b := testBoard(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fake" {
			t.Fatal(r.Method)
		}
		var data map[string]any
		if e := json.NewDecoder(r.Body).Decode(&data); e != nil {
			t.Fatal(e)
		}
		posts++
		switch posts {
		case 1:
			if r.URL.Path != "/api/v1/tasks" || data["due_datetime"] != now.UTC().Format(time.RFC3339) || data["duration"] != float64(45) || data["content"] != "test title" {
				t.Fatal(data)
			}
			return mock(`{"id":"new","content":"test title","due":{"date":"2027-01-08T09:30:00.000000"},"duration":{"unit":"minute","amount":45}}`), nil
		case 2:
			if r.URL.Path != "/api/v1/tasks/new" || len(data) != 1 || data["due_datetime"] != now.Add(2*time.Hour).UTC().Format(time.RFC3339) {
				t.Fatal(r.URL.Path, data)
			}
			return mock(`{"id":"new","content":"test title","due":{"date":"2027-01-08T11:30:00"},"duration":{"unit":"minute","amount":45}}`), nil
		case 3:
			if r.URL.Path != "/api/v1/tasks/new" || len(data) != 1 || data["due_date"] != "2027-01-08" {
				t.Fatal(data)
			}
			return mock(`{"id":"new","content":"test title","due":{"date":"2027-01-08"}}`), nil
		default:
			t.Fatal("unexpected retry")
		}
		return nil, nil
	})
	s, e := b.Execute(t.Context(), Snapshot{}, strings.Fields("add test title --due 2027-01-08 09:30 --duration 45m"), nil)
	if e != nil || len(s.Items) != 1 || !strings.Contains(s.List(), "09:30") {
		t.Fatal(e, s)
	}
	stale := s
	s.Items = append([]Task{{ID: "other", Title: "Other", Due: &Due{Date: "2026-10-10"}}}, s.Items...)
	if err := b.save(s); err != nil {
		t.Fatal(err)
	}
	s, e = b.Execute(t.Context(), stale, strings.Fields("time T01 11:30"), nil)
	if e != nil || s.Items[1].When() != "2027-01-08 11:30" || s.Items[0].ID != "other" {
		t.Fatal(e, s)
	}
	if _, e = b.Execute(t.Context(), stale, strings.Fields("time T01 12:30"), nil); e == nil {
		t.Fatal("stale write")
	}
	s, e = b.Execute(t.Context(), s, strings.Fields("time T02 clear"), nil)
	if e != nil || posts != 3 || s.Items[1].When() != "2027-01-08" {
		t.Fatal(e, s)
	}
}

func TestScheduleTagAndReorder(t *testing.T) {
	b := Demo()
	tag := func(string) (string, Origin, error) { return "origin", Origin{App: "mail", Item: "mail1"}, nil }
	s, e := b.Execute(t.Context(), Snapshot{}, strings.Fields("1 --due 2027-01-08 13:30"), tag)
	if e != nil || s.Items[0].Title != "origin" || s.Source(s.Items[0]) != "Mail" {
		t.Fatal(s, e)
	}
	s, e = b.Execute(t.Context(), s, strings.Fields("1 --time 11:45"), tag)
	if e != nil || len(s.Items) != 3 || s.Items[0].When() != "2027-01-08 11:45" {
		t.Fatal(s, e)
	}
	s, e = b.Execute(t.Context(), s, strings.Fields("due T02 2027-01-08 10:00"), nil)
	if e != nil || s.Items[0].ID != "demo1" {
		t.Fatal(s, e)
	}
	s, e = b.Execute(t.Context(), s, strings.Fields("repeat T02 every weekday at 09:00"), nil)
	if e != nil || !strings.Contains(s.List(), "weekday") {
		t.Fatal(s, e)
	}
	if s.Items[1].Due == nil || !s.Items[1].Due.Recurring {
		t.Fatal("repeat target missing")
	}
	if _, e = b.Execute(t.Context(), s, strings.Fields("time T02 14:00"), nil); e == nil {
		t.Fatal("lost recurrence")
	}
}

func TestScheduleRejectWrongReceipt(t *testing.T) {
	b := testBoard(t, func(*http.Request) (*http.Response, error) { return mock(`{"id":"other","content":"bad"}`), nil })
	s := Snapshot{Items: []Task{{ID: "current", Title: "example"}}, Sources: map[string]Origin{}}
	if e := b.save(s); e != nil {
		t.Fatal(e)
	}
	if _, e := b.Execute(t.Context(), s, strings.Fields("due T01 tomorrow"), nil); e == nil {
		t.Fatal("accepted wrong task")
	}
	got, e := b.Read()
	if e != nil || got.Items[0].Due != nil {
		t.Fatal("cache changed")
	}
}
