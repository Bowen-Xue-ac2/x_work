package todo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"github.com/Bowen-Xue-ac2/x_work/internal/localdata"
	"github.com/gofrs/flock"
)

type Origin struct {
	App   string
	Space string
	Peer  string
	Item  string
	URL   string
}

func protect(raw []byte, wrap bool) ([]byte, error) { return localdata.Protect(raw, wrap) }

// SealLocal and OpenLocal share the platform's user-bound cache protection
// with the desktop activity panel. Neither function handles API credentials.
func SealLocal(b []byte) ([]byte, error) { return protect(b, true) }
func OpenLocal(b []byte) ([]byte, error) { return protect(b, false) }

func (o Origin) Key() string {
	if o.Item == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{o.App, o.Space, o.Peer, o.Item}, "\x00"))))[:32]
}
func (o Origin) Label() string {
	switch o.App {
	case "wechat":
		return "WeChat"
	case "telegram":
		return "Telegram"
	case "whatsapp":
		return "WhatsApp"
	case "slack":
		return "Slack"
	case "notion":
		return "Notion"
	case "github":
		return "GitHub"
	case "mail":
		return "Mail"
	case "calendar":
		return "Calendar"
	case "drive":
		return "Drive"
	}
	return "X_WORK"
}

type Snapshot struct {
	detail     string
	Items      []Task
	Sources    map[string]Origin
	Updated    time.Time
	LastClosed string
}

func (s Snapshot) Pick(v string) (Task, error) {
	n, e := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(v), "T"))
	if e != nil || n < 1 || n > len(s.Items) {
		return Task{}, errors.New("请选择当前待办栏中的编号，例如 T01")
	}
	return s.Items[n-1], nil
}
func (s Snapshot) Source(t Task) string {
	if src, ok := s.Sources[t.ID]; ok {
		return src.Label()
	}
	for _, label := range t.Labels {
		switch strings.ToLower(label) {
		case "slack":
			return "Slack"
		case "wechat":
			return "WeChat"
		case "telegram":
			return "Telegram"
		case "whatsapp":
			return "WhatsApp"
		case "github":
			return "GitHub"
		case "notion":
			return "Notion"
		case "mail":
			return "Mail"
		case "calendar":
			return "Calendar"
		case "drive":
			return "Drive"
		case "x_work":
			return "X_WORK"
		}
	}
	return "Todoist"
}

func (s *Snapshot) sort() {
	due := func(t Task) string {
		if when := t.When(); when != "" {
			return when
		}
		if t.Deadline != nil {
			return t.Deadline.Date
		}
		return "9999-12-31 23:59"
	}
	sort.SliceStable(s.Items, func(i, j int) bool {
		a, b := s.Items[i], s.Items[j]
		if due(a) != due(b) {
			return due(a) < due(b)
		}
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		return a.ID < b.ID
	})
}

type Board struct {
	draftStore drafts.Store
	c          *Client
	file       string
	demo       *Snapshot
	demoMu     sync.RWMutex
	lastDemo   Task
	nextDemo   atomic.Uint64
}

func Open() (*Board, error) {
	c, e := Connect()
	if e != nil {
		return nil, e
	}
	dir, e := os.UserCacheDir()
	if e != nil {
		return nil, e
	}
	dir = filepath.Join(dir, "X_work", "todo")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	name := fmt.Sprintf("%x.bin", sha256.Sum256([]byte("todoist:"+c.account.User)))
	store, err := drafts.Local()
	if err != nil {
		return nil, err
	}
	return &Board{c: c, file: filepath.Join(dir, name), draftStore: store}, nil
}
func Demo() *Board {
	return &Board{demo: &Snapshot{Updated: time.Now(), Sources: map[string]Origin{}, Items: []Task{
		{ID: "demo1", Title: "Review launch notes", Labels: []string{"notion"}},
		{ID: "demo2", Title: "Confirm release checklist", Labels: []string{"slack"}},
	}}}
}
func (b *Board) Read() (Snapshot, error) {
	var s Snapshot
	if b == nil {
		return s, ErrLogin
	}
	if b.demo != nil {
		b.demoMu.RLock()
		defer b.demoMu.RUnlock()
		s = *b.demo
		s.Items = slices.Clone(s.Items)
		s.Sources = map[string]Origin{}
		for k, v := range b.demo.Sources {
			s.Sources[k] = v
		}
		return s, nil
	}
	raw, e := os.ReadFile(b.file)
	if os.IsNotExist(e) {
		return Snapshot{Sources: map[string]Origin{}}, nil
	}
	if e != nil {
		return s, errors.New("cannot read task cache")
	}
	data, e := protect(raw, false)
	if e != nil {
		return s, e
	}
	defer clear(data)
	if json.Unmarshal(data, &s) != nil || s.Sources == nil {
		return Snapshot{}, errors.New("invalid task cache")
	}
	return s, nil
}
func (b *Board) save(s Snapshot) error {
	if b.demo != nil {
		b.demoMu.Lock()
		defer b.demoMu.Unlock()
		*b.demo = s
		return nil
	}
	raw, e := json.Marshal(s)
	if e != nil {
		return e
	}
	defer clear(raw)
	sealed, e := protect(raw, true)
	if e != nil {
		return e
	}
	temp, e := os.CreateTemp(filepath.Dir(b.file), ".tasks-*")
	if e != nil {
		return e
	}
	defer os.Remove(temp.Name())
	_, e = temp.Write(sealed)
	closed := temp.Close()
	if e != nil {
		return e
	}
	if closed != nil {
		return closed
	}
	return os.Rename(temp.Name(), b.file)
}
func (b *Board) lock(ctx context.Context) (func(), error) {
	if b == nil {
		return nil, ErrLogin
	}
	if b.demo != nil {
		return func() {}, nil
	}
	l := flock.New(b.file + ".lock")
	ok, e := l.TryLockContext(ctx, 80*time.Millisecond)
	if e != nil || !ok {
		return nil, errors.New("Todoist 忙，请稍后刷新")
	}
	return func() { _ = l.Unlock() }, nil
}
func (b *Board) refresh(ctx context.Context, s Snapshot) (Snapshot, error) {
	if b.demo != nil {
		return s, nil
	}
	items, e := b.c.Tasks(ctx)
	if e != nil {
		return s, e
	}
	s.Items = items
	s.Updated = time.Now()
	s.sort()
	return s, b.save(s)
}
func (b *Board) Sync(ctx context.Context, force bool) (Snapshot, error) {
	unlock, e := b.lock(ctx)
	if e != nil {
		return Snapshot{}, e
	}
	defer unlock()
	s, e := b.Read()
	if e != nil {
		return s, e
	}
	if !force && time.Since(s.Updated) < time.Minute {
		return s, nil
	}
	return b.refresh(ctx, s)
}
func (b *Board) Add(ctx context.Context, title string, o Origin) (Snapshot, error) {
	return b.add(ctx, title, o, nil)
}
func (b *Board) add(ctx context.Context, title string, o Origin, opts schedule) (Snapshot, error) {
	title = Clean(title)
	if title == "" {
		return Snapshot{}, errors.New("请指定待办标题")
	}
	if len([]rune(title)) > 450 {
		title = string([]rune(title)[:447]) + "…"
	}
	unlock, e := b.lock(ctx)
	if e != nil {
		return Snapshot{}, e
	}
	defer unlock()
	s, e := b.Read()
	if e != nil {
		return s, e
	}
	key := o.Key()
	if key != "" {
		if time.Since(s.Updated) > time.Minute {
			s, e = b.refresh(ctx, s)
			if e != nil {
				return s, e
			}
		}
		for i, existing := range s.Items {
			if s.Sources[existing.ID].Key() == key || strings.HasSuffix(existing.Description, "X_WORK "+key) {
				s.Sources[existing.ID] = o
				if len(opts) > 0 {
					return b.setSchedule(ctx, s, i, opts)
				}
				return s, b.save(s)
			}
		}
	}
	label := o.Label()
	labels := []string{"todo", strings.ToLower(label)}
	description := ""
	if key != "" {
		description = label
		if strings.HasPrefix(o.URL, "https://") {
			description += " · " + o.URL
		}
		description += "\nX_WORK " + key
	}
	candidate := Task{Title: title, Description: description, Labels: labels}
	candidate, fields, e := opts.plan(candidate, time.Now())
	if e != nil {
		return s, e
	}
	if b.demo != nil {
		candidate.ID = fmt.Sprintf("d%d", b.nextDemo.Add(1))
	} else {
		store := b.draftStore
		if store.Dir == "" {
			store.Dir = filepath.Join(filepath.Dir(b.file), "drafts")
		}
		d := drafts.New("todo", filepath.Base(b.file), key, "Todoist · "+label)
		d.Body = []byte(title)
		d.State = "unconfirmed"
		if err := store.Save(d); err != nil {
			return s, fmt.Errorf("待办草稿保存失败，未提交 · %w", err)
		}
		candidate, e = b.c.create(ctx, candidate, fields)
		if e != nil {
			return s, fmt.Errorf("待办未确认 · 先 sync 核对 · x_work drafts show %s · %w", d.ID, e)
		}
		if store.Drop(d.ID) != nil {
			d.State = "saved"
			_ = store.Save(d)
		}
	}
	s.Items = append(s.Items, candidate)
	if key != "" {
		s.Sources[candidate.ID] = o
	}
	s.sort()
	if e = b.save(s); e != nil {
		return s, errors.New("Todoist 已创建，缓存写入失败，请刷新，勿重复提交")
	}
	return s, nil
}

// Resolve the displayed number once, then locate that task by ID under the
// same cache lock as create/complete. Sorting must never retarget a write.
func (b *Board) reschedule(ctx context.Context, seen Task, opts schedule) (Snapshot, error) {
	unlock, err := b.lock(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer unlock()
	s, err := b.Read()
	if err != nil {
		return s, err
	}
	for i, t := range s.Items {
		if t.ID == seen.ID {
			if t.Timing() != seen.Timing() {
				return s, errors.New("任务时间已变化，请 sync 后重新选择")
			}
			return b.setSchedule(ctx, s, i, opts)
		}
	}
	return s, errors.New("待办已更新，请重新选择")
}
func (b *Board) setSchedule(ctx context.Context, s Snapshot, index int, opts schedule) (Snapshot, error) {
	item, fields, err := opts.plan(s.Items[index], time.Now())
	if err != nil {
		return s, err
	}
	if b.demo == nil {
		item, err = b.c.schedule(ctx, item.ID, fields)
		if err != nil {
			return s, err
		}
	}
	s.Items[index] = item
	s.sort()
	if err = b.save(s); err != nil {
		return s, errors.New("Todoist 时间已更新，缓存写入失败，请 sync 核对")
	}
	return s, nil
}
func (b *Board) Complete(ctx context.Context, id string, reopen bool) (Snapshot, error) {
	unlock, e := b.lock(ctx)
	if e != nil {
		return Snapshot{}, e
	}
	defer unlock()
	s, e := b.Read()
	if e != nil {
		return s, e
	}
	if reopen {
		if id == "" || id != s.LastClosed {
			return s, errors.New("没有可恢复的上一项")
		}
	} else if !slices.ContainsFunc(s.Items, func(v Task) bool { return v.ID == id }) {
		return s, errors.New("待办已更新，请重新选择")
	}
	if b.demo == nil {
		if e = b.c.close(ctx, id, reopen); e != nil {
			return s, e
		}
	}
	if reopen {
		s.LastClosed = ""
		if b.demo != nil {
			s.Items = append(s.Items, b.lastDemo)
			s.sort()
		}
	} else {
		s.LastClosed = id
		if b.demo != nil {
			for _, t := range s.Items {
				if t.ID == id {
					b.lastDemo = t
					break
				}
			}
		}
		s.Items = slices.DeleteFunc(s.Items, func(t Task) bool { return t.ID == id })
	}
	s.Updated = time.Time{}
	if e = b.save(s); e != nil {
		return s, errors.New("操作已确认，缓存未写入，请刷新")
	}
	if b.demo != nil {
		return s, nil
	}
	// Closing a recurring task may advance its due date and leave it active.
	fresh, e := b.refresh(ctx, s)
	if e != nil {
		return s, errors.New("Todoist 已确认，刷新失败")
	}
	return fresh, nil
}
