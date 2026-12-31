// Package todo provides the application-independent Todoist layer for X_WORK.
package todo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	keyring "github.com/zalando/go-keyring"
)

const base = "https://api.todoist.com/api/v1"
const Service = "x_work.todoist"

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,96}$`)
var ErrLogin = errors.New("Todoist 未连接，使用 x_todo login")

type Account struct{ User, Token string }
type Client struct {
	account Account
	http    *http.Client
}
type Task struct {
	ID          string    `json:"id"`
	Title       string    `json:"content"`
	Description string    `json:"description,omitempty"`
	Labels      []string  `json:"labels,omitempty"`
	Priority    int       `json:"priority,omitempty"`
	Due         *Due      `json:"due,omitempty"`
	Duration    *Duration `json:"duration,omitempty"`
	Deadline    *Deadline `json:"deadline,omitempty"`
}

func Clean(v string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) {
			return ' '
		}
		return r
	}, v)), " ")
}
func newClient(a Account, rt http.RoundTripper) *Client {
	return &Client{a, &http.Client{Timeout: 14 * time.Second, Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func Connect() (*Client, error) {
	raw, e := keyring.Get(Service, "default")
	if e != nil {
		return nil, ErrLogin
	}
	var a Account
	if json.Unmarshal([]byte(raw), &a) != nil || a.Token == "" || !validID.MatchString(a.User) {
		return nil, ErrLogin
	}
	return newClient(a, nil), nil
}
func Login(ctx context.Context, token, expected string) error {
	token = strings.TrimSpace(token)
	if len(token) < 16 || strings.ContainsAny(token, " \t\r\n") {
		return errors.New("invalid Todoist credential")
	}
	c := newClient(Account{Token: token}, nil)
	var person struct {
		ID json.Number `json:"id"`
	}
	if e := c.call(ctx, "GET", "/user", nil, &person); e != nil {
		return e
	}
	user := person.ID.String()
	if !validID.MatchString(user) || expected != "" && user != expected {
		return errors.New("Todoist account mismatch, nothing saved")
	}
	c.account.User = user
	if _, e := c.Tasks(ctx); e != nil {
		return e
	}
	data, _ := json.Marshal(c.account)
	if keyring.Set(Service, "default", string(data)) != nil {
		return errors.New("cannot save Todoist authorization to system credentials")
	}
	return nil
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var reader io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return errors.New("invalid task data")
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return errors.New("invalid Todoist request")
	}
	req.Header.Set("Authorization", "Bearer "+c.account.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if method != "GET" {
			return errors.New("Todoist 写入未确认，请先刷新。没有重试")
		}
		return errors.New("Todoist 暂时不可用")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return ErrLogin
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Todoist HTTP %d", resp.StatusCode)
	}
	if out != nil && json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out) != nil {
		return errors.New("invalid Todoist response")
	}
	return nil
}
func (c *Client) Tasks(ctx context.Context) ([]Task, error) {
	tasks := []Task{}
	seen := map[string]bool{}
	cursor := ""
	for {
		if seen[cursor] || len(seen) > 200 {
			return nil, errors.New("invalid Todoist cursor")
		}
		seen[cursor] = true
		path := "/tasks?limit=100"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var page struct {
			Results []Task `json:"results"`
			Next    string `json:"next_cursor"`
		}
		if e := c.call(ctx, "GET", path, nil, &page); e != nil {
			return nil, e
		}
		if page.Results == nil {
			return nil, errors.New("missing task list")
		}
		for _, v := range page.Results {
			if !validID.MatchString(v.ID) {
				return nil, errors.New("invalid task ID")
			}
		}
		tasks = append(tasks, page.Results...)
		if page.Next == "" {
			return tasks, nil
		}
		cursor = page.Next
	}
}
func (c *Client) create(ctx context.Context, t Task, fields map[string]any) (Task, error) {
	var item Task
	in := map[string]any{"content": t.Title, "description": t.Description, "labels": t.Labels}
	for k, v := range fields {
		in[k] = v
	}
	if e := c.call(ctx, "POST", "/tasks", in, &item); e != nil {
		return Task{}, e
	}
	if !validID.MatchString(item.ID) {
		return Task{}, errors.New("未能核对 Todoist 回执，请先刷新")
	}
	return item, nil
}
func (c *Client) schedule(ctx context.Context, id string, fields map[string]any) (Task, error) {
	if !validID.MatchString(id) || len(fields) == 0 {
		return Task{}, errors.New("无效的任务或时间")
	}
	var updated Task
	if err := c.call(ctx, "POST", "/tasks/"+id, fields, &updated); err != nil {
		return Task{}, err
	}
	if updated.ID != id || updated.Title == "" {
		return Task{}, errors.New("Todoist 回执不匹配，请先 sync 核对")
	}
	return updated, nil
}
func (c *Client) close(ctx context.Context, id string, reopen bool) error {
	if !validID.MatchString(id) {
		return errors.New("invalid task ID")
	}
	method := "close"
	if reopen {
		method = "reopen"
	}
	return c.call(ctx, "POST", "/tasks/"+id+"/"+method, nil, nil)
}
