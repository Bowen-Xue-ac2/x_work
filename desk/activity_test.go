package desk

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Bowen-Xue-ac2/x_work/todo"
)

func TestActivityWindow(t *testing.T) {
	now := time.Unix(200000, 0)
	sample := func(age int64, id string) Activity {
		return Activity{When: now.Unix() - age, Body: "hello\x1b[2J\u202e\n世界", Source: todo.Origin{App: "mail", Space: "one", Peer: "INBOX", Item: id}}
	}
	other := sample(1, "1")
	other.Source.Space = "two"
	changed := sample(2, "1")
	changed.Body = "edited"
	entries := Window(now, []Activity{changed, other}, []Activity{sample(86400, "2"), sample(86401, "3"), sample(-1, "4"), sample(2, "1")})
	if len(entries) != 3 || entries[1].Body != "edited" || entries[0].Source.Space != "two" || entries[2].Source.Item != "2" || strings.ContainsAny(entries[0].Body, "\n\x1b\u202e") {
		t.Fatal("window, dedup, text or ordering")
	}
	f := Feed{State: FeedLive, Items: entries}
	if !f.Valid(0) || f.Valid(1) {
		t.Fatal("mail origin")
	}
	f.Items[0].Source.App = "slack"
	if f.Valid(0) {
		t.Fatal("cross-source")
	}
}
func TestWindowOmitsOnlyWhatsAppMetaAIReplies(t *testing.T) {
	now := time.Unix(200000, 0)
	prompt := Activity{When: now.Unix(), Slot: 5, Room: "Meta AI", Outgoing: true,
		Source: todo.Origin{App: "whatsapp", Space: "sample", Peer: "assistant@bot", Item: "prompt"}}
	reply := prompt
	reply.Outgoing, reply.Unread, reply.Source.Item = false, true, "reply"
	otherBot := reply
	otherBot.Room, otherBot.Source.Peer = "Another assistant", "second@bot"
	contact := reply
	contact.Source.Peer = "personal@s.whatsapp.net"
	group := reply
	group.Source.Peer = "team@g.us"
	telegram := reply
	telegram.Slot, telegram.Source.App = 4, "telegram"
	old := reply
	old.Room, old.Source.Item = "  META   AI ", "cached"
	items := Window(now, []Activity{prompt, reply, otherBot, contact, group, telegram}, []Activity{old, reply})
	if len(items) != 5 {
		t.Fatalf("kept %d entries", len(items))
	}
	got := map[string]Activity{}
	for _, a := range items {
		got[a.Source.Key()] = a
	}
	for _, a := range []Activity{prompt, otherBot, contact, group, telegram} {
		if v, ok := got[a.Source.Key()]; !ok || v.Outgoing != a.Outgoing || v.Unread != a.Unread {
			t.Fatalf("lost or changed %s", a.Source.Peer)
		}
	}
}

func TestActivityProtectedLocalCache(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows DPAPI")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	now := time.Now()
	a := Activity{When: now.Add(-time.Minute).Unix(), Slot: 4, Body: "private sample text", Source: todo.Origin{App: "telegram", Space: "dev", Peer: "a", Item: "1"}}
	count := 0
	s := ActivitySource{Slot: 4, Name: "Telegram", Scope: "test-only", Collect: func(context.Context, time.Time) Feed {
		count++
		if count > 1 {
			return Feed{State: FeedMissing}
		}
		return Feed{State: FeedLive, Items: []Activity{a}}
	}}
	path := s.key()
	if !strings.HasPrefix(path, filepath.Clean(os.Getenv("LOCALAPPDATA"))+string(os.PathSeparator)) {
		t.Fatal("cache root")
	}
	if f := s.load(t.Context(), false); len(f.Items) != 1 {
		t.Fatal("live")
	}
	buf, e := os.ReadFile(path)
	if e != nil || bytes.Contains(buf, []byte(a.Body)) {
		t.Fatal("not protected")
	}
	if v, ok := s.Resolve(a.Source.Key()); !ok || v.Body != a.Body {
		t.Fatal("deep link")
	}
	if f := s.load(t.Context(), false); f.State != FeedLocal || len(f.Items) != 1 {
		t.Fatal("offline fallback")
	}
	s.Scope = "other"
	if _, ok := s.Resolve(a.Source.Key()); ok {
		t.Fatal("stale deep link after account switch")
	}
	if f := s.load(t.Context(), true); len(f.Items) != 0 || count != 2 {
		t.Fatal("cache-only should not fetch")
	}
}
