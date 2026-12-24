package desk

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Route int

const (
	Stay Route = iota
	Parent
	Home
)

// Only exact, standalone commands navigate. Never match a prefix of a chat
// message, a folder name, an editor buffer, or a pasted multiline draft.
func Navigate(line string) Route {
	if strings.ContainsAny(line, "\r\n") {
		return Stay
	}
	fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), ":"))
	if len(fields) == 0 || len(fields) > 2 || !strings.EqualFold(fields[0], "cd") {
		return Stay
	}
	if len(fields) == 1 || fields[1] == ".." {
		return Parent
	}
	if strings.EqualFold(fields[1], "home") {
		return Home
	}
	return Stay
}

// A child of the picker simply exits. A standalone client launches the same
// installed dashboard once the alternate screen and account locks are released.
var ErrReturnHome = errors.New("return to X_WORK")

func ReturnHome(demo, plain bool) error {
	if os.Getenv("X_WORK_PICKER") == "nested" {
		return ErrReturnHome
	}
	if os.Getenv("X_WORK_PICKER") == "1" {
		return nil
	}
	base := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(base) {
		return errors.New("X_WORK launcher unavailable")
	}
	script := filepath.Join(base, "Microsoft", "WindowsApps", "x_work.ps1")
	if _, e := os.Stat(script); e != nil {
		return errors.New("X_WORK launcher unavailable")
	}
	args := []string{"-NoProfile", "-NoLogo", "-File", script}
	if plain {
		args = append(args, "--no-color")
	}
	if demo {
		args = append(args, "--demo")
	}
	cmd := exec.Command("pwsh.exe", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

type layer struct {
	screen  string
	offset  int
	restore func() bool
}

func (s *Shell) navigate(direction Route) (bool, string) {
	if direction == Parent {
		if len(s.layers) > 0 {
			frame := s.layers[len(s.layers)-1]
			if frame.restore != nil && !frame.restore() {
				s.notice = "Pending edits · status"
				return false, ""
			}
			s.layers[len(s.layers)-1] = layer{}
			s.layers = s.layers[:len(s.layers)-1]
			s.screen = frame.screen
			s.offset = frame.offset
			s.prompt = s.Prompt()
			s.notice = ""
			s.frozen = nil
			s.input.Reset()
			s.choices = nil
			return false, ""
		}
		if s.HasParent != nil && s.HasParent() {
			return false, "cd .."
		}
	}
	if !s.Done("exit") {
		s.notice = "Pending edits · status"
		return false, ""
	}
	s.home = true
	return true, ""
}
