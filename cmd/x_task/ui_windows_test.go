package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"encoding/json"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/windows"
)

func demoModel(t *testing.T) *model {
	t.Helper()
	c, e := parse([]string{"--demo"})
	if e != nil {
		t.Fatal(e)
	}
	m := newModel(c)
	t.Cleanup(m.close)
	return m
}

func TestCommandsRejectReusedOwner(t *testing.T) {
	v := example()
	old := v.Procs[1]
	for _, row := range []any{v.Services[0], v.Ports[0], old} {
		if p, ok := processTarget(v, row); !ok || p.ident != old.ident {
			t.Fatalf("cannot resolve %T", row)
		}
	}
	v.Procs[1].Born++
	for _, row := range []any{v.Services[0], v.Ports[0], old} {
		if _, ok := processTarget(v, row); ok {
			t.Fatalf("wrong owner for %T", row)
		}
		if _, err := plan(v, "priority below", row); err == nil {
			t.Fatalf("action retargeted for %T", row)
		}
	}
}

func TestGroupSockets(t *testing.T) {
	c := socket{Proto: "TCP", Address: "127.0.0.1", Port: 7897, PID: 123, State: "connected"}
	l := c
	l.State = "listen"
	diff := c
	diff.PID++
	other := c
	other.Port++
	g := groupSockets([]socket{c, diff, c, l, other, c})
	if len(g) != 4 || g[0].State != "listen" || g[0].Count != 1 || g[1].PID != 123 || g[1].Count != 3 || g[2].PID != 124 || g[3].Port != 7898 {
		t.Fatal(g)
	}
}
func key(m *model, k rune) tea.Cmd { _, job := m.Update(tea.KeyPressMsg{Code: k}); return job }
func TestScreens(t *testing.T) {
	m := demoModel(t)
	for _, plain := range []bool{true, false} {
		m.plain = plain
		for _, sz := range [][2]int{{31, 9}, {52, 15}, {78, 22}, {104, 23}, {120, 31}, {185, 42}} {
			m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			for i := range tabs {
				m.goTo(i)
				if len(m.rows) == 0 {
					t.Fatal(tabs[i], "empty demo")
				}
				for _, view := range []rune{0, tea.KeyEnter, tea.KeyF1} {
					if view != 0 {
						key(m, view)
					}
					s := m.View().Content
					if plain && s != ansi.Strip(s) {
						t.Fatal("NO_COLOR")
					}
					rows := strings.Split(s, "\n")
					if len(rows) != sz[1] {
						t.Fatal("height", sz, len(rows))
					}
					for _, line := range rows {
						if ansi.StringWidth(line) != sz[0] {
							t.Fatalf("width %d %v %q", ansi.StringWidth(line), sz, line)
						}
					}
					if sz[0] >= 78 && !strings.Contains(s, "Todoist") {
						t.Fatal("missing rail", sz)
					}
				}
			}
		}
	}
}
func TestKeyboard(t *testing.T) {
	m := demoModel(t)
	if m.Init() != nil {
		t.Fatal("offline")
	}
	key(m, '8')
	if m.page != portsPage {
		t.Fatal("ports")
	}
	key(m, tea.KeyEnter)
	if !strings.Contains(strings.Join(m.shown, "\n"), "mihomo.exe") {
		t.Fatal("port owner")
	}
	m.command("cd ..")
	if len(m.shown) > 0 || m.page != portsPage {
		t.Fatal("parent")
	}
	key(m, 'c')
	m.input.SetValue("cd serv")
	key(m, tea.KeyTab)
	key(m, tea.KeyEnter)
	if m.page != servicesPage {
		t.Fatal("completion")
	}
	key(m, '1')
	key(m, tea.KeyF5)
	if !m.tree {
		t.Fatal("tree")
	}
	key(m, tea.KeyF4)
	m.input.SetValue("mihomo|编辑器")
	key(m, tea.KeyEnter)
	if len(m.rows) != 1 {
		t.Fatal("filter", len(m.rows))
	}
	key(m, tea.KeyF9)
	if m.waiting != nil {
		t.Fatal("demo action")
	}
	key(m, tea.KeyEsc)
	key(m, 'f')
	prev := m.selection().key
	key(m, 'm')
	if m.selection().key != prev {
		t.Fatal("follow")
	}
	key(m, tea.KeyF8)
	if _, ok := m.rail.TaskView(m.w, m.h, false); !ok {
		t.Fatal("todo pane")
	}
	key(m, tea.KeyEsc)
	if m.command("cd home") == nil || !m.home {
		t.Fatal("home")
	}
}
func TestRelatedPages(t *testing.T) {
	m := demoModel(t)
	m.command("filter mihomo")
	key(m, 's')
	if m.page != servicesPage || len(m.rows) != 1 || m.selection().key != "demo-net" {
		t.Fatal("service", m.notice)
	}
	key(m, 'o')
	if m.page != portsPage || len(m.rows) != 1 || m.selection().item.(socket).Port != 7897 {
		t.Fatal("socket", m.notice)
	}
	key(m, 'd')
	if m.page != details || len(m.rows) != 1 || m.selection().item.(proc).PID != 42 {
		t.Fatal("owner")
	}
	m.command("cd ..")
	if m.page != portsPage || len(m.rows) != 1 {
		t.Fatal("ports parent")
	}
	key(m, tea.KeyEsc)
	if m.page != servicesPage {
		t.Fatal("service parent")
	}
	m.command("cd ..")
	if m.page != processes || m.filter != "mihomo" || len(m.rows) != 1 || m.scope.label != "" {
		t.Fatal("position lost")
	}
	m.command("goto users")
	if m.page != users || len(m.rows) != 1 {
		t.Fatal("session")
	}
	m.command("goto details")
	if m.page != details || len(m.rows) != len(m.v.Procs) {
		t.Fatal("user tasks")
	}
	m.goTo(portsPage)
	key(m, tea.KeyEnter)
	key(m, 'd')
	if m.page != details || m.shown != nil || len(m.rows) != 1 {
		t.Fatal("from inspection")
	}
	m.v.Procs[1].Born++
	m.rebuild()
	if len(m.rows) != 0 {
		t.Fatal("relation followed a reused PID")
	}
	m.goTo(activity)
	m.gotoKey("browser.exe")
	key(m, 'd')
	if len(m.rows) != 2 {
		t.Fatal("history must match exact image", len(m.rows))
	}
	m.command("cd ..")
	if m.selection().key != "browser.exe" {
		t.Fatal("history lost")
	}
	m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	if m.mode != "filter" {
		t.Fatal("Ctrl+F")
	}
	key(m, tea.KeyEsc)
	m.Update(tea.KeyPressMsg{Code: 'n', Mod: tea.ModAlt})
	if m.mode != "cmd" || m.input.Value() != "run " {
		t.Fatal("alt+n")
	}
}

func TestConfirmOwnerAndScroll(t *testing.T) {
	m := demoModel(t)
	m.demo = false
	m.goTo(servicesPage)
	key(m, tea.KeyF9)
	if m.waiting == nil || !strings.Contains(m.waiting.label, "stop service demo-net") {
		t.Fatal("service host selected for termination")
	}
	key(m, tea.KeyEsc)
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	executed := false
	m.waiting = &pending{strings.Repeat("example ", 50) + "finish", func() error { executed = true; return nil }}
	if key(m, 'y') != nil || m.waiting == nil || executed {
		t.Fatal("approved truncated target")
	}
	key(m, tea.KeyEnd)
	if !strings.Contains(m.View().Content, "finish") {
		t.Fatal("incomplete preview")
	}
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y", IsRepeat: true})
	if m.waiting == nil {
		t.Fatal("held key")
	}
	job := key(m, 'y')
	if job == nil {
		t.Fatal("no confirmation")
	}
	job()
	if !executed {
		t.Fatal("not executed")
	}
}

func TestSelectionSafety(t *testing.T) {
	m := demoModel(t)
	m.demo = false
	key(m, ':')
	m.input.SetValue("end")
	m.index = 1
	key(m, tea.KeyEnter)
	if m.waiting == nil || !strings.Contains(m.waiting.label, "PID 41 ") {
		t.Fatal("selection moved during input", m.notice)
	}
	key(m, tea.KeyEsc)
	if m.waiting != nil {
		t.Fatal("cancel")
	}
	key(m, tea.KeyF9)
	if m.waiting == nil || !strings.Contains(m.waiting.label, "PID 42 ") {
		t.Fatal("wrong PID")
	}
	m.index = 2
	key(m, 'n')
	if m.waiting != nil {
		t.Fatal("cancel after selection changed")
	}
}
func TestCommands(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c, err := parse([]string{"ports", "7897", "--once"})
	if err != nil || c.page != portsPage || !c.plain || c.filter != "7897" {
		t.Fatal(c, err)
	}
	for _, args := range [][]string{{"--demo", "end", "1234", "--apply"}, {"--apply", "ps"}, {"--interval", "0"}, {"--limit", "a"}, {"--sort", "bla"}} {
		if _, e := parse(args); e == nil {
			t.Fatal("bad arguments accepted", args)
		}
	}
	v := example()
	for _, s := range []string{"end 42", "endtree 41", "priority 42 normal", "service restart demo-net", "startup disable Example", "user disconnect 1", "affinity 41 3", "eco 41 on", "run notepad.exe"} {
		if act, e := plan(v, s, nil); e != nil || act.call == nil || act.label == "" {
			t.Fatal(s, e)
		}
	}
	for _, s := range []string{"end", "end xxx", "end 4", "end 41 42", "service stop dem", "startup disable Ex", "user disconnect 11", "affinity 41 0", "priority 42 weird", "run"} {
		if _, e := plan(v, s, nil); e == nil {
			t.Fatal("unsafe", s)
		}
	}
	v.Startup = append(v.Startup, entry{Name: "Example", Source: "Machine"})
	if _, e := plan(v, "startup disable Example", nil); e == nil {
		t.Fatal("ambiguity")
	}
	if !match("abc", "AB|xy|!yz") || match("abcd", "ab|!cd") || match("abc", "!ABC") {
		t.Fatal("filter")
	}
	data, _ := json.Marshal(entry{Name: "App", target: "sensitive arguments", original: []byte("private")})
	if strings.Contains(string(data), "sensitive") || strings.Contains(string(data), "original") {
		t.Fatal("startup args disclosed")
	}
}
func TestPIDReuse(t *testing.T) {
	v := example()
	v.Procs[0].Born = v.Procs[3].Born + 1
	if len(descendants(v, v.Procs[0])) != 2 {
		t.Fatal("reused parent adopted earlier children")
	}
	s := sampler{}
	ps, e := s.processes()
	if e != nil {
		t.Fatal(e)
	}
	me, ok := findProcess(snapshot{Procs: ps}, uint32(os.Getpid()))
	if !ok {
		t.Fatal("no own process")
	}
	me.Born++
	if _, e := checked(me, 0); !errors.Is(e, expired) {
		t.Fatal("reused PID accepted", e)
	}
}
func TestLoopbackOwner(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ps, e := ports()
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range ps {
		if p.PID == uint32(os.Getpid()) && int(p.Port) == l.Addr().(*net.TCPAddr).Port && p.State == "listen" {
			return
		}
	}
	t.Fatal("owned listener not found")
}
func TestManagedChild(t *testing.T) {
	if os.Getenv("X_TASK_TEST_HELPER") == "1" {
		time.Sleep(20 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestManagedChild$")
	cmd.Env = append(os.Environ(), "X_TASK_TEST_HELPER=1")
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	s := sampler{}
	ps, e := s.processes()
	if e != nil {
		t.Fatal(e)
	}
	child, ok := findProcess(snapshot{Procs: ps}, uint32(cmd.Process.Pid))
	if !ok || child.Parent != uint32(os.Getpid()) {
		t.Fatal("not test child")
	}
	if e = controlProcess(child, "priority", "below"); e != nil {
		t.Fatal(e)
	}
	h, e := checked(child, 0)
	if e != nil {
		t.Fatal(e)
	}
	c, e := windows.GetPriorityClass(h)
	windows.CloseHandle(h)
	if e != nil || c != windows.BELOW_NORMAL_PRIORITY_CLASS {
		t.Fatal("priority", c, e)
	}
	if e = controlProcess(child, "end", ""); e != nil {
		t.Fatal(e)
	}
	_ = cmd.Wait()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Fatal("child termination")
	}
}
