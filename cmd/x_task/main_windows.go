package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Bowen-Xue-ac2/x_work/desk"
	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

const help = `X_TASK   /   Windows · X_WORK β
x_task                       Live task manager · x_work 8
x_task --once                One snapshot · automatic when piped
x_task --tree --sort mem     Tree · sibling sort · I reverses order
x_task --filter "go|!host"   Name, PID or status · | alternatives · ! excludes
x_task --interval 2s         Refresh every 250ms–60s
x_task --json --limit 20     Snapshot + machine-readable rows
x_task --no-color            Plain text · also respects NO_COLOR=1
x_task --demo                Offline fixture · no actions
Views   1 processes   2 performance   3 history   4 startup
        5 users   6 details   7 services   8 ports
x_task ports 7897            Local TCP/UDP port → PID
x_task performance gpu       GPU engines · also try cpu, memory, disk, net or link
x_task services mihomo       Filter services by name
x_task show 1234             Inspect a PID, image, parent, memory and ports
x_task wait 1234             Analyze Windows thread wait chains
x_task history --interval 3s App CPU and I/O deltas while monitoring
History is in memory since launch. I/O includes device I/O, not just disk.
Network rates are per adapter. GPU shows busiest engine. — means unavailable.
Sort    cpu mem io gpu pid name time threads handles read write commit session vram
Live    Tab / Shift+Tab or 1–8    arrows / PgUp PgDn    Enter inspect
        F1 help   F2 setup   F3 / find   F4 filter   F5 tree   F6 sort
        F7 / ] raise   [ lower   F8 Todoist   F9 end   F10 quit
        P CPU   M RAM   N PID   T time   I invert   F follow   A windowed
        Space pause   +/- expand/collapse   R refresh   Esc back
        Ctrl+F filter   Alt+N new task   Del end   D details   S services   O ports
        Services: F9 or Del stops only the selected service after confirmation
        :goto services / ports / users / history   Scope to the selected process
        :goto details   Show tasks for this user, app, service or port · Esc back
        : command   Tab complete   cd services   cd ..   cd home
        :todo T01   :interval 2s   :sort io   :filter browser   :show 1234
Actions in the terminal require confirmation. Omit the PID to use the selection.
Shell actions preview first. Append --apply to run one exact command.
  x_task run notepad.exe        Launch directly, no shell evaluation
  x_task switch 1234            switch / close / minimize / maximize / restore
  x_task location 1234          location / properties
  x_task priority 1234 below    idle / below / normal / above / high
  x_task affinity 1234 0x3      CPU bit mask in this processor group
  x_task eco 1234 on            EcoQoS on / off (system-managed)
  x_task end 1234               Force termination · unsaved work can be lost
  x_task endtree 1234           Terminate captured descendants first
  x_task service start Spooler  start / stop / restart / pause / continue
  x_task startup disable NAME   enable / disable · desktop Run and startup folders
  x_task user disconnect 2      disconnect / signout · may end a login session
Windows tools (explicit commands) · native, resmon, startup-settings, services-console
Use native for OS app/network history, memory dumps and protected Windows controls.
No automatic elevation. Only manage programs and sessions you own.`

type config struct {
	options
	demo, plain, once, json, apply, help bool
	limit                                int
	interval                             time.Duration
	words                                []string
}

func interval(s string) (time.Duration, error) {
	if _, e := strconv.ParseFloat(s, 64); e == nil {
		s += "s"
	}
	d, e := time.ParseDuration(s)
	if e != nil || d < 250*time.Millisecond || d > time.Minute {
		return 0, errors.New("interval 250ms … 60s")
	}
	return d, nil
}
func parse(args []string) (config, error) {
	c := config{options: options{sort: "cpu", collapsed: map[ident]bool{}}, interval: time.Second, plain: os.Getenv("NO_COLOR") != ""}
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch w {
		case "--":
			c.words = append(c.words, args[i+1:]...)
			i = len(args)
		case "--help", "-h", "help":
			c.help = true
			return c, nil
		case "--version":
			return c, errors.New("use --version on its own")
		case "--demo":
			c.demo = true
		case "--no-color", "-C":
			c.plain = true
		case "--once":
			c.once = true
		case "--json":
			c.json = true
			c.once = true
		case "--apply":
			c.apply = true
		case "--tree", "-t":
			c.tree = true
		case "--reverse":
			c.reverse = true
		case "--apps":
			c.onlyApps = true
		case "--sort", "-s", "--filter", "-F", "--limit", "--interval":
			i++
			if i == len(args) {
				return c, fmt.Errorf("%s requires a value", w)
			}
			val := args[i]
			switch w {
			case "--sort", "-s":
				if !slices.Contains(keys, val) {
					return c, errors.New("sort: " + strings.Join(keys, " "))
				}
				c.sort = val
			case "--filter", "-F":
				c.filter = val
			case "--limit":
				n, e := strconv.Atoi(val)
				if e != nil || n < 1 {
					return c, errors.New("positive limit required")
				}
				c.limit = n
				c.once = true
			case "--interval":
				d, e := interval(val)
				if e != nil {
					return c, e
				}
				c.interval = d
			}
		default:
			if strings.HasPrefix(w, "-") {
				return c, fmt.Errorf("unknown option %s · use -- for program arguments", w)
			}
			c.words = append(c.words, w)
		}
	}
	if len(c.words) > 0 {
		n := pageNum(c.words[0])
		if n >= 0 && !(n == startup && len(c.words) > 1 && (c.words[1] == "enable" || c.words[1] == "disable")) && !((c.words[0] == "service" || c.words[0] == "svc") && len(c.words) > 1 && slices.Contains([]string{"start", "stop", "restart", "pause", "continue"}, c.words[1])) {
			c.page = n
			if len(c.words) > 1 {
				c.filter = strings.Join(c.words[1:], " ")
			}
			c.words = nil
		} else {
			c.once = true
		}
	}
	if c.apply && (c.demo || len(c.words) == 0 || c.words[0] == "show" || c.words[0] == "wait") {
		return c, errors.New("--apply requires a real action")
	}
	return c, nil
}
func example() snapshot {
	v := snapshot{summary: summary{At: time.Now(), CPU: 26.5, Total: 16 << 30, Available: 9 << 30, Commit: 10 << 30, Limit: 24 << 30, Cores: []float64{15, 45, 24, 22}, GPU: 18, DiskBusy: 14, Down: 1000000, Up: 86000, DiskRead: 3400000, DiskWrite: 800000, Disks: []disk{{Name: "0 C:", Read: 3400000, Write: 800000, Busy: 14, LatencyMS: 0.35, Queue: 1}}, Hardware: Hardware{Sockets: 1, PhysicalCores: 2, InstalledRAM: 16 << 30}, Engines: []gpuEngine{{0, 0, "3D", 18}, {0, 1, "Copy", 4}}, Adapters: []link{{Name: "Wi-Fi", Down: 1000000, Up: 86000, Physical: true}}}, Services: []service{{"demo-net", "Demo network", "running", 42, 133000000000000001}}, Startup: []entry{{Name: "Example", Program: "example.exe", Status: "enabled", Source: "User"}}, Users: []session{{1, "Demo", "Console", "active"}}, Ports: []socket{{"TCP", "127.0.0.1", "listen", 7897, 42, 1, 133000000000000001}}}
	for i, n := range []string{"terminal.exe", "mihomo.exe", "x_work.exe", "x_task.exe", "editor.exe", "browser.exe", "browser.exe", "search.exe", "render.exe", "audio.exe", "x_chat.exe"} {
		p := proc{ident: ident{uint32(i + 41), 133000000000000000 + int64(i)}, Name: n, Working: uint64(50+i*38) << 20, Threads: 12, Session: 1, CPU: float64(11-i) / 2, GPU: float64(i), Window: i == 0 || i == 4 || i == 5, ReadRate: float64(i * 13000), WriteRate: float64(i * 7000)}
		if i == 2 || i == 3 || i == 10 {
			p.Parent = 41
		}
		if i == 6 {
			p.Parent = 46
		}
		v.Procs = append(v.Procs, p)
		v.Threads += uint64(p.Threads)
		v.History = append(v.History, history{Name: n, Ticks: int64(i) * 1e8, Last: v.At, Active: 1, Peak: p.Working})
	}
	return v
}
func oneShot(c config) error {
	v := example()
	if !c.demo {
		s := sampler{}
		only := -1
		if len(c.words) == 0 && (c.page == portsPage || c.page == servicesPage || c.page == startup) {
			only = c.page
		}
		if len(c.words) == 0 && only < 0 {
			s.perf = newCounters()
		}
		defer s.close()
		var e error
		v, e = s.samplePage(true, only)
		if e != nil {
			return e
		}
		if len(c.words) == 0 && only < 0 {
			delay := 350 * time.Millisecond
			if c.page == activity {
				delay = c.interval
			}
			time.Sleep(delay)
			v, e = s.sample(false)
			if e != nil {
				return e
			}
		}
	}
	if len(c.words) > 0 {
		if c.words[0] == "show" || c.words[0] == "wait" {
			if len(c.words) != 2 {
				return errors.New(c.words[0] + " PID")
			}
			p, e := pidTarget(v, c.words[1])
			if e != nil {
				return e
			}
			var lines []string
			if c.words[0] == "wait" {
				lines, e = waits(p, c.demo)
				if e != nil {
					return e
				}
			} else {
				lines = describe(v, p, c.demo)
			}
			if c.json {
				return json.NewEncoder(os.Stdout).Encode(lines)
			}
			fmt.Println(strings.Join(lines, "\n"))
			return nil
		}
		line := strings.Join(c.words, " ")
		if c.words[0] == "run" {
			line = "run " + windows.ComposeCommandLine(c.words[1:])
		}
		job, e := plan(v, line, nil)
		if e != nil {
			return e
		}
		if c.json {
			return errors.New("--json supports read commands only")
		}
		if !c.apply {
			fmt.Println("Preview ·", job.label, "· append --apply to confirm")
			return nil
		}
		if err := job.call(); err != nil {
			return err
		}
		fmt.Println("Requested ·", job.label)
		return nil
	}
	head, rows := c.list(v, 120)
	if c.limit > 0 && c.limit < len(rows) {
		rows = rows[:c.limit]
	}
	if c.json {
		items := make([]any, 0, len(rows))
		for _, r := range rows {
			if r.item == nil {
				items = append(items, r.text)
			} else {
				items = append(items, r.item)
			}
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			Page     string
			System   summary
			Rows     []any
			Warnings []string
		}{tabs[c.page], v.summary, items, v.Warnings})
	}
	fmt.Printf("X_TASK  %s   %s   CPU %s   RAM %s   %d rows\n", tabs[c.page], v.At.Format("15:04:05"), pct(v.CPU), pct(v.memPct()), len(rows))
	if c.page == activity {
		fmt.Println("Sample window ·", c.interval)
	}
	for _, w := range v.Warnings {
		fmt.Println("!", clean(w))
	}
	fmt.Println(head)
	for _, r := range rows {
		fmt.Println(strings.TrimRight(r.text, " "))
	}
	return nil
}
func run(args []string) error {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("X_TASK · X_WORK β")
		return nil
	}
	c, e := parse(args)
	if e != nil {
		return e
	}
	if c.help {
		fmt.Println(help)
		return nil
	}
	if c.once || !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return oneShot(c)
	}
	m := newModel(c)
	defer m.close()
	_, e = tea.NewProgram(m, tea.WithColorProfile(desk.Profile(!c.plain))).Run()
	m.close()
	if e == nil && m.home {
		return desk.ReturnHome(c.demo, c.plain)
	}
	return e
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "x_task ·", clean(e.Error()))
		os.Exit(1)
	}
}
