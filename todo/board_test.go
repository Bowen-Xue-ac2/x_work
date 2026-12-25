package todo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func mock(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}
func testBoard(t *testing.T, rt transport) *Board {
	t.Helper()
	return &Board{file: filepath.Join(t.TempDir(), "board.bin"), c: newClient(Account{User: "test", Token: "fake"}, rt)}
}
func TestPaginationAndStaleCache(t *testing.T) {
	offline := false
	b := testBoard(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.todoist.com" || r.Header.Get("Authorization") != "Bearer fake" || r.URL.Path != "/api/v1/tasks" || r.Method != "GET" {
			t.Fatal("request routing")
		}
		if r.URL.Query().Get("cursor") == "" {
			return mock(`{"results":[{"id":"a","content":"Small"}],"next_cursor":"more"}`), nil
		}
		if offline {
			return nil, errors.New("private")
		}
		return mock(`{"results":[{"id":"b","content":"Important","priority":4}]}`), nil
	})
	s, e := b.Sync(t.Context(), true)
	if e != nil || len(s.Items) != 2 || s.Items[0].ID != "b" {
		t.Fatal(e, s)
	}
	offline = true
	if _, e = b.Sync(t.Context(), true); e == nil || strings.Contains(e.Error(), "private") {
		t.Fatal(e)
	}
	again, e := b.Read()
	if e != nil || len(again.Items) != 2 {
		t.Fatal("lost complete list", e)
	}
}

func TestTodoWriteFailureLeavesCopy(t *testing.T) {
	b := testBoard(t, func(r *http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	if _, err := b.Add(t.Context(), "saved title", Origin{}); err == nil || !strings.Contains(err.Error(), "drafts show") {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(b.file), "drafts"))
	if err != nil || len(entries) != 1 {
		t.Fatal("missing local copy", err)
	}
}
func TestTagCloseReopenAndNoPrivateIdentifiers(t *testing.T) {
	posts := 0
	closed := false
	b := testBoard(t, func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/tasks":
			if posts == 0 || closed {
				return mock(`{"results":[]}`), nil
			}
			return mock(`{"results":[{"id":"1","content":"project"}]}`), nil
		case "POST /api/v1/tasks":
			posts++
			raw, _ := io.ReadAll(r.Body)
			if strings.Contains(string(raw), "secret-chat") || strings.Contains(string(raw), "private-id") {
				t.Error("private routing data in payload")
			}
			var v Task
			if json.Unmarshal(raw, &v) != nil || v.Title != "project" || len(v.Labels) != 2 || v.Labels[0] != "todo" {
				t.Fatal("task shape")
			}
			v.ID = "1"
			body, _ := json.Marshal(v)
			return mock(string(body)), nil
		case "POST /api/v1/tasks/1/close":
			closed = true
			return mock(""), nil
		case "POST /api/v1/tasks/1/reopen":
			closed = false
			return mock(""), nil
		}
		t.Fatal(r.URL.Path)
		return nil, nil
	})
	tag := Origin{App: "wechat", Peer: "secret-chat", Item: "private-id"}
	s, e := b.Add(t.Context(), "project", tag)
	if e != nil || len(s.Items) != 1 || s.Source(s.Items[0]) != "WeChat" {
		t.Fatal(e)
	}
	if _, e = b.Add(t.Context(), "project", tag); e != nil || posts != 1 {
		t.Fatal("duplicate tag")
	}
	s, e = b.Execute(t.Context(), s, []string{"done", "T01"}, nil)
	if e != nil || len(s.Items) != 0 || !closed {
		t.Fatal("close", e)
	}
	s, e = b.Execute(t.Context(), s, []string{"undo"}, nil)
	if e != nil || len(s.Items) != 1 || closed {
		t.Fatal("reopen", e)
	}
}
func TestNumberUsesShownID(t *testing.T) {
	b := Demo()
	shown, _ := b.Read()
	b.demo.Items[0], b.demo.Items[1] = b.demo.Items[1], b.demo.Items[0]
	updated, e := b.Execute(context.Background(), shown, []string{"done", "T01"}, nil)
	if e != nil || len(updated.Items) != 1 || updated.Items[0].ID != shown.Items[1].ID {
		t.Fatal("completed wrong task", e)
	}
}
func TestNoRetryOnUncertainPost(t *testing.T) {
	calls := 0
	b := testBoard(t, func(r *http.Request) (*http.Response, error) { calls++; return nil, errors.New("do not echo") })
	if _, e := b.Add(t.Context(), "example", Origin{}); e == nil || calls != 1 || strings.Contains(e.Error(), "do not echo") {
		t.Fatal(e)
	}
}
func TestBoardCacheAtRest(t *testing.T) {
	b := testBoard(t, nil)
	if e := b.save(Snapshot{Items: []Task{{ID: "1", Title: "Demo"}}, Sources: map[string]Origin{}, Updated: time.Now()}); e != nil {
		t.Fatal(e)
	}
	if info, e := os.Stat(b.file); e != nil || info.Size() == 0 {
		t.Fatal("missing cache")
	}
	if e := os.WriteFile(b.file, []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := b.Read(); e == nil {
		t.Fatal("invalid cache accepted")
	}
}
