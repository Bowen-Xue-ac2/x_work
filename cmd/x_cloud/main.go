// Windows host for x_cal and x_drive. The provider process lives for one
// terminal session and communicates on inherited pipes only.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bowen-Xue-ac2/x_work/desk"
	"github.com/Bowen-Xue-ac2/x_work/todo"
	"golang.org/x/term"
)

type response struct {
	Parent bool     `json:"parent"`
	Prompt string   `json:"prompt"`
	Text   string   `json:"text"`
	Error  string   `json:"error"`
	Hints  []string `json:"hints"`
	Tools  []string `json:"tools"`
	Items  []struct {
		Title  string
		Origin todo.Origin
	} `json:"items"`
}
type host struct {
	offline, demo bool
	mode          string
	command       *exec.Cmd
	input         io.WriteCloser
	output        *bufio.Reader
	data          response
	width         int
	color         bool
}

func (h *host) start() error {
	p, e := os.Executable()
	if e != nil {
		return e
	}
	path := filepath.Join(filepath.Dir(p), "cloud", "index.mjs")
	node := filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe")
	if _, e = os.Stat(node); e != nil {
		node, e = exec.LookPath("node")
		if e != nil {
			return errors.New("install Node.js 22 or newer")
		}
	}
	c := exec.Command(node, path, h.mode)
	hideConsole(c)
	c.Stderr = io.Discard
	h.command = c
	h.input, e = c.StdinPipe()
	if e != nil {
		return e
	}
	out, e := c.StdoutPipe()
	if e != nil {
		return e
	}
	h.output = bufio.NewReaderSize(out, 65536)
	return c.Start()
}
func (h *host) close() { _ = h.input.Close(); _ = h.command.Wait() }
func (h *host) ask(args []string, line string) error {
	return h.checkpointRequest(args, line)
}
func (h *host) request(args []string, line string) error {
	b, e := json.Marshal(map[string]any{"args": args, "line": line, "color": h.color, "width": h.width, "cwd": workingDirectory()})
	if e != nil {
		return e
	}
	if _, e = h.input.Write(append(b, '\n')); e != nil {
		return errors.New("provider disconnected · check state before retrying")
	}
	raw, e := h.output.ReadBytes('\n')
	var v response
	if e != nil || json.Unmarshal(raw, &v) != nil {
		return errors.New("provider unavailable or invalid response · no retry")
	}
	if v.Hints == nil {
		v.Hints = h.data.Hints
	}
	if len(v.Tools) == 0 {
		v.Tools = h.data.Tools
	}
	h.data = v
	if v.Error != "" {
		return errors.New(todo.Clean(v.Error))
	}
	return nil
}
func workingDirectory() string { dir, _ := os.Getwd(); return dir }
func (h *host) tag(ref string) (string, todo.Origin, error) {
	n, e := strconv.Atoi(ref)
	if e != nil || n < 1 || n > len(h.data.Items) {
		return "", todo.Origin{}, errors.New("todo N [title]")
	}
	item := h.data.Items[n-1]
	if item.Origin.Item == "" {
		return "", todo.Origin{}, errors.New("choose an event or file")
	}
	return item.Title, item.Origin, nil
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, todo.Clean(e.Error()))
		os.Exit(1)
	}
}
func run() error {
	mode := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	if mode != "x_cal" && mode != "x_drive" {
		return errors.New("use x_cal or x_drive")
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "drafts" {
		return cloudDrafts(os.Stdout, mode, args[1:])
	}
	if slices.Contains(args, "--version") {
		fmt.Println(mode + " · X_WORK β")
		return nil
	}
	tty := term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stdin.Fd()))
	interactive := tty
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--demo", "--offline", "--no-color":
		case "--account", "--calendar", "--provider", "--tz", "-w":
			i++
		default:
			interactive = false
		}
	}
	h := &host{mode: mode, width: 96, color: tty && os.Getenv("NO_COLOR") == "" && !slices.Contains(args, "--no-color") && !slices.Contains(args, "--json")}
	h.offline = slices.Contains(args, "--offline")
	h.demo = slices.Contains(args, "--demo")
	if e := h.start(); e != nil {
		return e
	}
	defer h.close()
	if args == nil {
		args = []string{}
	}
	if interactive {
		args = append(slices.Clone(args), "--interactive")
	}
	if e := h.ask(args, ""); e != nil {
		return e
	}
	if !interactive {
		fmt.Println(h.data.Text)
		return nil
	}
	demo := slices.Contains(args, "--demo")
	offline := slices.Contains(args, "--offline")
	s := desk.NewShell(demo, h.color)
	s.StartAtTop = true
	if offline {
		s.Rail.Offline = true
	}
	s.Resize = func(w int) { h.width = w }
	s.Prompt = func() string { return h.data.Prompt }
	s.HasParent = func() bool { return h.data.Parent }
	s.Bookmark = func(line string) func() bool {
		if strings.Fields(line)[0] == "todo" {
			return func() bool { return true }
		}
		return nil
	}
	s.Done = func(line string) bool { return slices.Contains([]string{"exit", "quit", "q", "quit!"}, line) }
	s.Execute = func(line string) error {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "drafts" {
			return cloudDrafts(&s.Capture, h.mode, fields[1:])
		}
		if len(fields) > 0 && fields[0] == "vim" && h.mode == "x_cal" {
			if len(fields) != 2 {
				return errors.New("vim N · edit an event description")
			}
			return h.editCalendar(&s.Capture, fields[1])
		}
		if len(fields) > 0 && fields[0] == "todo" {
			if offline {
				if len(fields) > 1 {
					return errors.New("offline")
				}
				s.ShowTasks(s.Rail.State)
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
			defer cancel()
			return s.Todo(ctx, fields[1:], h.tag)
		}
		if e := h.ask(nil, line); e != nil {
			return e
		}
		if h.data.Text != "" {
			fmt.Fprintln(&s.Capture, h.data.Text)
		}
		return nil
	}
	s.Complete = func(prefix, word string) []string {
		var out []string
		choices := append(slices.Clone(h.data.Hints), "todo", "quit", "drafts")
		if h.mode == "x_cal" {
			choices = append(choices, "vim")
		}
		if prefix == "todo " {
			choices = []string{"add", "done", "sync", "undo", "ls"}
		} else if prefix == "schema " || prefix == "call " {
			choices = h.data.Tools
		} else if prefix != "" {
			choices = []string{"--apply", "--dry-run", "--json"}
		}
		for _, s := range choices {
			if strings.HasPrefix(s, word) {
				out = append(out, s)
			}
		}
		return out
	}
	fmt.Fprintln(&s.Capture, h.data.Text)
	return s.Run()
}
