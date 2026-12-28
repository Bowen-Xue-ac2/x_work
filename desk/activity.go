package desk

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Bowen-Xue-ac2/x_work/todo"
	"github.com/gofrs/flock"
	"golang.org/x/term"
)

const (
	FeedLive    = "live"
	FeedLocal   = "local"
	FeedPartial = "partial"
	FeedMissing = "unavailable"
	FeedCold    = "pending"
	FeedSlots   = 6
	FeedWindow  = 24 * time.Hour
)

// Activity is a single message or mail envelope. Slot zero is mail, 1–5
// match x_chat. Origin is exactly the same identity used by in-app todo N.
type Activity struct {
	When             int64
	Slot             int
	Room, From, Body string
	Outgoing, Unread bool
	Source           todo.Origin
}
type Feed struct {
	Login       bool
	Slot        int
	Name, State string
	AsOf        int64
	Items       []Activity
}
type ActivitySource struct {
	Slot        int
	Name, Scope string
	Collect     func(context.Context, time.Time) Feed
	Close       func()
	visible     func([]Activity) []Activity
}

// Apply local visibility after joining the cached and live views. Keeping
// the underlying feed intact also makes restoring a hidden item reversible.
func (s *ActivitySource) SetVisibility(f func([]Activity) []Activity) { s.visible = f }

func (f Feed) Valid(slot int) bool {
	if f.Slot != slot || slot < 0 || slot >= FeedSlots {
		return false
	}
	switch f.State {
	case FeedLive, FeedLocal, FeedPartial, FeedMissing, FeedCold:
	default:
		return false
	}
	app := [FeedSlots]string{"mail", "slack", "slack", "wechat", "telegram", "whatsapp"}[slot]
	for _, a := range f.Items {
		if a.Slot != slot || a.Source.App != app || a.Source.Item == "" || a.Source.Space == "" || a.Source.Peer == "" {
			return false
		}
	}
	return true
}

// IsWhatsAppMetaAI requires a bot address as well as the conversation name.
// A contact or group called Meta AI still receives normal notifications.
func IsWhatsAppMetaAI(peer, name string) bool {
	return strings.HasSuffix(peer, "@bot") &&
		strings.EqualFold(strings.Join(strings.Fields(name), " "), "Meta AI")
}

// Window removes expired entries on every read, even if the network is down.
// New observations replace stale copies, including edits and read flags.
func Window(now time.Time, items ...[]Activity) []Activity {
	minStamp := now.Add(-FeedWindow).Unix()
	seen := make(map[string]bool)
	var out []Activity
	for _, list := range items {
		for _, v := range list {
			if v.When < minStamp || v.When > now.Unix() {
				continue
			}
			// Apply on every read so old cached replies cannot return offline.
			if !v.Outgoing && v.Slot == 5 && v.Source.App == "whatsapp" && IsWhatsAppMetaAI(v.Source.Peer, v.Room) {
				continue
			}
			id := v.Source.Key()
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			v.Room = todo.Clean(v.Room)
			v.From = todo.Clean(v.From)
			v.Body = todo.Clean(v.Body)
			if v.Body == "" {
				v.Body = "· 附件或非文本消息"
			}
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b Activity) int {
		if a.When > b.When {
			return -1
		}
		if a.When < b.When {
			return 1
		}
		if a.Slot != b.Slot {
			return a.Slot - b.Slot
		}
		if cmp := strings.Compare(a.Source.Peer, b.Source.Peer); cmp != 0 {
			return cmp
		}
		return strings.Compare(b.Source.Item, a.Source.Item)
	})
	return out
}

func (s ActivitySource) key() string {
	root, err := os.UserCacheDir()
	if err != nil || s.Scope == "" || runtime.GOOS != "windows" {
		return ""
	}
	// Changing an account, workspace or credential invalidates the old pane.
	sum := sha256.Sum256([]byte(fmt.Sprintf("home/1/%d/%s", s.Slot, s.Scope)))
	return filepath.Join(root, "X_work", "home", fmt.Sprintf("%x.bin", sum))
}
func (s ActivitySource) cached(path string) Feed {
	f := Feed{Slot: s.Slot, Name: todo.Clean(s.Name), State: FeedCold}
	if path == "" {
		return f
	}
	stat, e := os.Lstat(path)
	if e != nil || !stat.Mode().IsRegular() || stat.Size() > 64<<20 {
		return f
	}
	buf, e := os.ReadFile(path)
	if e != nil {
		return f
	}
	raw, e := todo.OpenLocal(buf)
	if e != nil {
		return f
	}
	defer clear(raw)
	var prev Feed
	if json.Unmarshal(raw, &prev) != nil || !prev.Valid(s.Slot) || prev.AsOf > time.Now().Unix()+60 {
		return f
	}
	prev.Name = f.Name
	prev.Items = Window(time.Now(), prev.Items)
	if prev.AsOf < time.Now().Add(-FeedWindow).Unix() {
		return f
	}
	return prev
}

// Resolve handles a notification picked by a person. Only a scoped digest
// travels through the process list, never a channel ID or message content.
func (s ActivitySource) Resolve(key string) (Activity, bool) {
	if len(key) != 32 || s.Scope == "" {
		return Activity{}, false
	}
	for _, v := range s.cached(s.key()).Items {
		if v.Source.Key() == key {
			return v, true
		}
	}
	return Activity{}, false
}
func saveFeed(path string, f Feed) bool {
	if path == "" || !f.Valid(f.Slot) {
		return false
	}
	data, e := json.Marshal(f)
	if e != nil {
		return false
	}
	defer clear(data)
	sealed, e := todo.SealLocal(data)
	if e != nil {
		return false
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), ".home-*")
	if e != nil {
		return false
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(sealed)
	if tmp.Close() != nil || e != nil {
		return false
	}
	return os.Rename(tmp.Name(), path) == nil
}
func (s ActivitySource) load(ctx context.Context, onlyCache bool) Feed {
	if s.Close != nil {
		defer s.Close()
	}
	path := s.key()
	old := s.cached(path)
	if s.Scope == "" || s.Collect == nil {
		old.State = FeedMissing
		return old
	}
	if onlyCache {
		return old
	}
	if path != "" && os.MkdirAll(filepath.Dir(path), 0700) == nil {
		guard := flock.New(path + ".lock")
		ok, e := guard.TryLock()
		if e == nil && ok {
			defer guard.Unlock()
		} else if e == nil {
			if old.AsOf == 0 {
				old.State = FeedCold
			} else {
				old.State = FeedLocal
			}
			return old
		} else {
			// A read-only profile can still show the in-memory result.
			path = ""
		}
	}
	now := time.Now()
	f := s.Collect(ctx, now.Add(-FeedWindow))
	f.Name = todo.Clean(s.Name)
	f.Slot = s.Slot
	if !f.Valid(s.Slot) || f.State == FeedMissing || f.State == FeedCold {
		old.State = FeedMissing
		if old.AsOf != 0 {
			old.State = FeedLocal
		}
		return old
	}
	f.AsOf = now.Unix()
	if f.State == FeedPartial || f.State == FeedLocal {
		f.Items = Window(time.Now(), f.Items, old.Items)
	} else {
		f.Items = Window(time.Now(), f.Items)
	}
	if ctx.Err() == nil && path != "" {
		saveFeed(path, f)
	}
	return f
}

// WorkFeed is the private child protocol. Standard invocation prints only
// counts. A dedicated anonymous pipe receives the user-selected local data.
func WorkFeed(parent context.Context, args []string, makeSource func(bool) ActivitySource) int {
	pipe, cached := false, false
	for _, v := range args {
		switch v {
		case "--pipe":
			pipe = true
		case "--cached":
			cached = true
		case "--summary":
		default:
			return 2
		}
	}
	ctx, stop := context.WithTimeout(parent, 70*time.Second)
	defer stop()
	if pipe {
		if term.IsTerminal(int(os.Stdout.Fd())) || term.IsTerminal(int(os.Stdin.Fd())) {
			return 2
		}
		// Closing the reader in the home panel stops network work and device CLIs.
		go func() { _, _ = io.Copy(io.Discard, os.Stdin); stop() }()
	}
	source := makeSource(cached)
	f := source.load(ctx, cached)
	if source.visible != nil {
		f.Items = source.visible(f.Items)
	}
	if pipe {
		if json.NewEncoder(os.Stdout).Encode(f) != nil {
			return 1
		}
	} else {
		outgoing := 0
		for _, a := range f.Items {
			if a.Outgoing {
				outgoing++
			}
		}
		fmt.Printf("slot %d · %s · 24h · received %d · sent %d\n", f.Slot, f.State, len(f.Items)-outgoing, outgoing)
	}
	return 0
}
