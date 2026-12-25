package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Bowen-Xue-ac2/x_work/drafts"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"unicode/utf8"
)

func cloudDrafts(w io.Writer, mode string, args []string) error {
	s, err := drafts.Local()
	if err != nil {
		return err
	}
	return s.Run(w, strings.TrimPrefix(mode, "x_"), "", args)
}

// Keep only directly entered text. Never record logins, sharing links,
// arbitrary tool payloads or file bytes. These copies cannot be replayed.
func (h *host) writeText(args []string, line string) (string, string) {
	if h.demo || h.offline {
		return "", ""
	}
	fields := args
	if line != "" {
		fields = strings.Fields(line)
	}
	if slices.Contains(fields, "--dry-run") {
		return "", ""
	}
	for len(fields) > 0 {
		switch fields[0] {
		case "--account", "-w", "--provider", "--tz", "--calendar":
			if len(fields) < 2 {
				return "", ""
			}
			fields = fields[2:]
		case "--json", "--no-color":
			fields = fields[1:]
		default:
			cmd := strings.ToLower(fields[0])
			if len(fields) < 2 {
				return "", ""
			}
			if h.mode == "x_cal" && slices.Contains([]string{"add", "new", "move", "mv", "rename"}, cmd) || h.mode == "x_drive" && slices.Contains([]string{"mkdir", "rename", "touch", "cp", "mv", "copy", "move"}, cmd) {
				if line == "" {
					v, _ := json.Marshal(args)
					line = string(v)
				}
				return cmd, line
			}
			return "", ""
		}
	}
	return "", ""
}
func (h *host) checkpointRequest(args []string, line string) error {
	cmd, body := h.writeText(args, line)
	if cmd == "" {
		return h.request(args, line)
	}
	s, err := drafts.Local()
	if err != nil {
		return err
	}
	entry := drafts.New(strings.TrimPrefix(h.mode, "x_"), "", h.data.Prompt, strings.TrimSpace(h.data.Prompt+" "+cmd))
	entry.Body = []byte(body)
	entry.State = "unconfirmed"
	if err = s.Save(entry); err != nil {
		return fmt.Errorf("no local checkpoint · not submitted · %w", err)
	}
	if err = h.request(args, line); err != nil {
		return fmt.Errorf("%w · verify before retry · x_work drafts show %s", err, entry.ID)
	}
	if s.Drop(entry.ID) != nil {
		entry.State = "accepted"
		if s.Save(entry) != nil {
			return errors.New("accepted · could not update local receipt · do not resubmit")
		}
	}
	return nil
}

type calendarText struct {
	ID          string `json:"id"`
	ETag        string `json:"etag"`
	Description string `json:"description"`
}

func (h *host) event(ref, expected string) (calendarText, error) {
	var ev calendarText
	if err := h.request([]string{"open", ref, "--json"}, ""); err != nil {
		return ev, err
	}
	if json.Unmarshal([]byte(h.data.Text), &ev) != nil || ev.ID == "" || ev.ID != expected {
		return ev, errors.New("event changed · refresh")
	}
	return ev, nil
}
func (h *host) editCalendar(w io.Writer, ref string) error {
	title, origin, err := h.tag(ref)
	if err != nil || origin.App != "calendar" {
		return errors.New("use agenda then vim N")
	}
	before, err := h.event(ref, origin.Item)
	if err != nil {
		return err
	}
	s, err := drafts.Local()
	if err != nil {
		return err
	}
	args, err := drafts.Vim()
	if err != nil {
		return err
	}
	account := origin.Space
	if h.demo {
		account = "demo/" + account
	}
	entry := drafts.New("cal", account, origin.Peer+"/"+origin.Item, title)
	entry.Base = []byte(before.Description)
	name, err := s.Begin(entry, ".md", entry.Base)
	if err != nil {
		return err
	}
	vim := exec.Command(args[0], append(args[1:], "--", name)...)
	vim.Stdin, vim.Stdout, vim.Stderr = os.Stdin, os.Stdout, os.Stderr
	runErr := vim.Run()
	if err = s.Finish(entry); err != nil {
		return fmt.Errorf("draft %s · %w", entry.ID, err)
	}
	if runErr != nil || !utf8.Valid(entry.Body) {
		return fmt.Errorf("editor failed or invalid UTF-8 · draft %s", entry.ID)
	}
	body := strings.ReplaceAll(string(entry.Body), "\r\n", "\n")
	if body == strings.ReplaceAll(before.Description, "\r\n", "\n") {
		_ = s.Drop(entry.ID)
		fmt.Fprintln(w, "No changes.")
		return nil
	}
	if h.offline {
		fmt.Fprintln(w, "Offline · draft", entry.ID)
		return nil
	}
	after, err := h.event(ref, origin.Item)
	if err != nil || after.ETag != before.ETag || after.Description != before.Description {
		return fmt.Errorf("event changed or unavailable · no overwrite · draft %s", entry.ID)
	}
	patch, _ := json.Marshal(map[string]string{"description": body})
	entry.State = "unconfirmed"
	if err = s.Save(entry); err != nil {
		return err
	}
	err = h.request([]string{"edit", ref, string(patch), "--json"}, "")
	var saved calendarText
	if err != nil || json.Unmarshal([]byte(h.data.Text), &saved) != nil || saved.ID != origin.Item || saved.Description != body {
		return fmt.Errorf("verify event before retry · local draft %s", entry.ID)
	}
	entry.State = "synced"
	if err = s.Save(entry); err != nil {
		return errors.New("Calendar accepted · receipt not saved · do not retry")
	}
	fmt.Fprintln(w, "Updated · Calendar ·", todo.Clean(title), "· local copy", entry.ID)
	return nil
}
