// Package drafts keeps editor checkpoints independent of network availability.
// Each editing session gets its own ID. An interrupted editor's working file
// always takes precedence over the checkpoint that opened it.
package drafts

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Bowen-Xue-ac2/x_work/internal/localdata"
)

type Store struct{ Dir string }
type Entry struct {
	ID, App, Account, Target, Label, State string
	Updated                                time.Time
	Body, Base                             []byte
	Extra                                  json.RawMessage
	Ext                                    string
}

var valid = regexp.MustCompile(`^[a-f0-9]{12}$`)
var extension = regexp.MustCompile(`^\.[a-zA-Z0-9_-]{1,24}$`)

func Local() (Store, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	if dir := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(dir) {
		root = dir
	}
	return Store{filepath.Join(root, "X_work", "drafts")}, nil
}
func New(app, account, target, label string) *Entry {
	var id [6]byte
	rand.Read(id[:])
	return &Entry{ID: hex.EncodeToString(id[:]), App: app, Account: account, Target: target, Label: label, State: "local"}
}
func (s Store) path(id string) string { return filepath.Join(s.Dir, id+".bin") }
func (s Store) Save(e *Entry) error {
	if !valid.MatchString(e.ID) || e.App == "" || !filepath.IsAbs(s.Dir) {
		return errors.New("invalid draft location")
	}
	e.Updated = time.Now()
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	sealed, err := localdata.Protect(raw, true)
	if err != nil {
		return errors.New("cannot protect local draft")
	}
	if err = os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".checkpoint-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(sealed); err == nil {
		err = tmp.Sync()
	}
	if closed := tmp.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path(e.ID))
}
func (s Store) Load(id string) (*Entry, error) {
	if !valid.MatchString(id) {
		return nil, errors.New("use the ID from drafts")
	}
	raw, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, errors.New("draft not found")
	}
	plain, err := localdata.Protect(raw, false)
	if err != nil {
		return nil, errors.New("draft unavailable to this user")
	}
	var e Entry
	if json.Unmarshal(plain, &e) != nil || e.ID != id || e.App == "" {
		return nil, errors.New("invalid draft")
	}
	if e.Ext != "" {
		if !extension.MatchString(e.Ext) {
			return nil, errors.New("invalid local file type")
		}
		name := s.Work(&e)
		if info, x := os.Lstat(name); x == nil {
			if !info.Mode().IsRegular() {
				return nil, errors.New("unsafe working file")
			}
			b, x := os.ReadFile(name)
			if x != nil {
				return nil, x
			}
			e.Body = b
			e.Updated = info.ModTime()
			e.State = "editor"
		} else if !os.IsNotExist(x) {
			return nil, x
		}
	}
	return &e, nil
}
func (s Store) Drop(id string) error {
	if !valid.MatchString(id) {
		return errors.New("invalid draft ID")
	}
	return os.Remove(s.path(id))
}
func (s Store) List(app, account string) ([]Entry, error) {
	files, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	var failed int
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".bin")
		if !ok || !valid.MatchString(id) || !f.Type().IsRegular() {
			continue
		}
		e, err := s.Load(id)
		if err != nil {
			failed++
			continue
		}
		if (app == "" || app == e.App) && (account == "" || account == e.Account) {
			e.Body = nil
			e.Base = nil
			e.Extra = nil
			entries = append(entries, *e)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Updated.After(entries[j].Updated) })
	if failed > 0 {
		return entries, fmt.Errorf("%d unreadable checkpoints", failed)
	}
	return entries, nil
}
func (s Store) Work(e *Entry) string { return filepath.Join(s.Dir, e.ID+".work"+e.Ext) }
func (s Store) Begin(e *Entry, ext string, initial []byte) (string, error) {
	if !extension.MatchString(ext) {
		ext = ".txt"
	}
	e.Body = initial
	e.Ext = ext
	e.State = "editor"
	if err := s.Save(e); err != nil {
		return "", err
	}
	name := s.Work(e)
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if _, err = f.Write(initial); err == nil {
		err = f.Sync()
	}
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}

// Finish only removes the plaintext working copy after a durable replacement.
func (s Store) Finish(e *Entry) error {
	if !valid.MatchString(e.ID) || !extension.MatchString(e.Ext) {
		return errors.New("invalid editor session")
	}
	current, err := s.Load(e.ID)
	if err != nil {
		return err
	}
	if current.State != "editor" || current.Ext != e.Ext {
		return errors.New("editor session changed")
	}
	name := s.Work(e)
	if _, err = os.Lstat(name); err != nil {
		return err
	}
	e.Body = current.Body
	e.State = "local"
	if err = s.Save(e); err != nil {
		return fmt.Errorf("working file retained at %s · %w", name, err)
	}
	if err = os.Remove(name); err != nil {
		return fmt.Errorf("working file retained at %s · %w", name, err)
	}
	e.Ext = ""
	return nil
}
func text(v string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return ' '
		}
		return r
	}, v)
}

// Run never replays a write. The owning app validates its target on recovery.
func (s Store) Run(w io.Writer, app, account string, args []string) error {
	if len(args) == 0 || len(args) == 1 && (args[0] == "list" || args[0] == "ls") {
		entries, err := s.List(app, account)
		fmt.Fprintln(w, "  Local drafts · show ID · before ID · export ID FILE [--before]")
		for _, e := range entries {
			fmt.Fprintf(w, "  %s  %s  %-8s %-12s %s\n", e.ID, e.Updated.Local().Format("01-02 15:04:05"), e.App, e.State, strings.Join(strings.Fields(text(e.Label)), " "))
		}
		if len(entries) == 0 && err == nil {
			fmt.Fprintln(w, "  No saved drafts.")
		}
		return err
	}
	before := len(args) == 4 && args[0] == "export" && args[3] == "--before"
	if !before && !(len(args) == 2 && (args[0] == "show" || args[0] == "before")) && !(len(args) == 3 && args[0] == "export") {
		return errors.New("drafts [list | show ID | before ID | export ID FILE [--before]]")
	}
	e, err := s.Load(args[1])
	if err != nil {
		return err
	}
	if app != "" && e.App != app || account != "" && e.Account != account {
		return errors.New("draft belongs to another app or account")
	}
	if before || args[0] == "before" {
		if e.Base == nil {
			return errors.New("no original text in this draft")
		}
		e.Body = e.Base
	}
	if args[0] == "show" || args[0] == "before" {
		if !utf8.Valid(e.Body) {
			return errors.New("use export for this file")
		}
		_, err = fmt.Fprintln(w, text(strings.ReplaceAll(string(e.Body), "\r\n", "\n")))
		return err
	}
	f, err := os.OpenFile(args[2], os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(e.Body); err == nil {
		err = f.Sync()
	}
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err == nil {
		fmt.Fprintln(w, "Exported ·", text(args[2]))
	}
	return err
}
