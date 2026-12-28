package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bowen-Xue-ac2/x_work/desk"
)

const (
	processes = iota
	performance
	activity
	startup
	users
	details
	servicesPage
	portsPage
)

var tabs = []string{"processes", "performance", "history", "startup", "users", "details", "services", "ports"}
var keys = []string{"cpu", "mem", "io", "gpu", "pid", "name", "time", "threads", "handles", "read", "write", "commit", "session", "vram"}

func pageNum(n string) int {
	switch strings.ToLower(n) {
	case "ps", "ls", "top":
		return processes
	case "perf", "stat":
		return performance
	case "apps", "apphistory":
		return activity
	case "startups":
		return startup
	case "sessions":
		return users
	case "service", "svc":
		return servicesPage
	case "net", "port":
		return portsPage
	}
	if i, e := strconv.Atoi(n); e == nil && i > 0 && i <= len(tabs) {
		return i - 1
	}
	return slices.Index(tabs, strings.ToLower(n))
}
func size(n uint64) string {
	units := "BKMGTPE"
	i := 0
	x := float64(n)
	for x >= 1024 && i+1 < len(units) {
		i++
		x /= 1024
	}
	if i == 0 || x >= 100 {
		return fmt.Sprintf("%.0f%c", x, units[i])
	}
	return fmt.Sprintf("%.1f%c", x, units[i])
}
func rate(n float64) string {
	if n < 0 {
		return "—"
	}
	return size(uint64(n)) + "/s"
}
func pct(v float64) string {
	if v < 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", v)
}
func duration(n int64) string {
	t := max(0, n) / 10000000
	return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
}
func stamp(b int64) string {
	if b <= 0 {
		return "—"
	}
	return time.Unix(b/10000000-11644473600, 0).Local().Format("2006-01-02 15:04:05")
}
func ratio(f, t uint64) float64 {
	if t == 0 {
		return -1
	}
	return 100 * float64(f) / float64(t)
}
func (v summary) memPct() float64 { return ratio(v.Total-v.Available, v.Total) }
func meter(x float64, w int) string {
	if x < 0 {
		return strings.Repeat("·", w)
	}
	n := min(w, max(0, int(math.Round(x*float64(w)/100))))
	return strings.Repeat("━", n) + strings.Repeat("┄", w-n)
}
func spark(h []float64, w int) string {
	if len(h) > w {
		h = h[len(h)-w:]
	}
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", w-len(h)))
	for _, v := range h {
		if v < 0 {
			b.WriteRune('·')
		} else {
			b.WriteRune('▁' + rune(min(7, int(v*8/100))))
		}
	}
	return b.String()
}
func match(s, pattern string) bool {
	if pattern == "" {
		return true
	}
	s = strings.ToLower(s)
	ok, include := false, false
	for _, x := range strings.Split(strings.ToLower(pattern), "|") {
		x = strings.TrimSpace(x)
		if x == "" || x == "!" {
			continue
		}
		if x[0] == '!' {
			if strings.Contains(s, x[1:]) {
				return false
			}
			continue
		}
		include = true
		ok = ok || strings.Contains(s, x)
	}
	return !include || ok
}

type options struct {
	page                    int
	sort, filter            string
	tree, reverse, onlyApps bool
	collapsed               map[ident]bool
}

func procOrder(a, b proc, key string) int {
	switch key {
	case "name":
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	case "pid":
		return cmp.Compare(a.PID, b.PID)
	case "session":
		return cmp.Compare(a.Session, b.Session)
	case "mem":
		return cmp.Compare(b.Working, a.Working)
	case "commit":
		return cmp.Compare(b.Commit, a.Commit)
	case "gpu":
		return cmp.Compare(b.GPU, a.GPU)
	case "vram":
		return cmp.Compare(b.VRAM, a.VRAM)
	case "io":
		return cmp.Compare(b.ReadRate+b.WriteRate, a.ReadRate+a.WriteRate)
	case "read":
		return cmp.Compare(b.ReadRate, a.ReadRate)
	case "write":
		return cmp.Compare(b.WriteRate, a.WriteRate)
	case "time":
		return cmp.Compare(b.Ticks, a.Ticks)
	case "threads":
		return cmp.Compare(b.Threads, a.Threads)
	case "handles":
		return cmp.Compare(b.Handles, a.Handles)
	default:
		return cmp.Compare(b.CPU, a.CPU)
	}
}
func (o options) ordered(v snapshot) []proc {
	list := slices.Clone(v.Procs)
	slices.SortFunc(list, func(a, b proc) int {
		n := procOrder(a, b, o.sort)
		if o.reverse {
			n = -n
		}
		if n == 0 {
			n = cmp.Compare(a.PID, b.PID)
		}
		return n
	})
	return list
}

// Parent PIDs can be reused while children are still running.
func hierarchy(ps []proc) ([]proc, map[uint32][]proc) {
	index := map[uint32]proc{}
	for _, p := range ps {
		index[p.PID] = p
	}
	var roots []proc
	children := map[uint32][]proc{}
	for _, p := range ps {
		if parent, ok := index[p.Parent]; ok && p.Parent != p.PID && parent.Born <= p.Born {
			children[p.Parent] = append(children[p.Parent], p)
		} else {
			roots = append(roots, p)
		}
	}
	return roots, children
}

type row struct {
	key, text, search string
	item              any
}

func pidKey(p proc) string { return fmt.Sprintf("p:%d:%d", p.PID, p.Born) }
func formatProcess(p proc, prefix string, width int, verbose bool) (string, string) {
	flag := " "
	if p.Window {
		flag = "●"
	}
	if p.Hung {
		flag = "!"
	}
	left := fmt.Sprintf("%6d %s", p.PID, flag)
	head := "   PID  "
	fields := fmt.Sprintf(" %6s %6s", pct(p.CPU), size(p.Working))
	names := "    CPU    RAM"
	add := func(key, val string, w int) {
		fields += fmt.Sprintf(" %*s", w, val)
		names += fmt.Sprintf(" %*s", w, key)
	}
	if verbose {
		add("PPID", fmt.Sprint(p.Parent), 6)
		if width >= 68 {
			add("Sess", fmt.Sprint(p.Session), 4)
			add("Pri", fmt.Sprint(p.Priority), 3)
			add("Th", fmt.Sprint(p.Threads), 4)
		}
		if width >= 85 {
			add("Hndl", fmt.Sprint(p.Handles), 5)
			add("Commit", size(p.Commit), 6)
		}
	} else if width >= 53 {
		if width >= 78 {
			add("Read/s", rate(p.ReadRate), 8)
			add("Write/s", rate(p.WriteRate), 8)
		} else {
			add("I/O", rate(p.ReadRate+p.WriteRate), 8)
		}
	}
	if width >= 72 {
		add("GPU", pct(p.GPU), 6)
	}
	if width >= 99 {
		add("VRAM", size(p.VRAM), 6)
		add("CPU time", duration(p.Ticks), 10)
	}
	if width >= 116 && !verbose {
		add("Th", fmt.Sprint(p.Threads), 4)
		add("Hndl", fmt.Sprint(p.Handles), 6)
	}
	n := max(8, width-8-len(names))
	return head + desk.Fit("Image", n) + names, left + desk.Fit(prefix+clean(p.Name), n) + fields
}
func (o options) list(v snapshot, width int) (string, []row) {
	var rows []row
	head := ""
	add := func(key, text, extra string, item any) {
		if match(text+" "+extra, o.filter) {
			rows = append(rows, row{key, clean(text), clean(extra), item})
		}
	}
	switch o.page {
	case processes, details:
		head, _ = formatProcess(proc{}, "", width, o.page == details)
		ordered := o.ordered(v)
		roots, children := hierarchy(ordered)
		seen := map[uint32]bool{}
		var visit func(proc, int)
		visit = func(p proc, depth int) {
			if seen[p.PID] {
				return
			}
			seen[p.PID] = true
			group := "background"
			if p.Session == 0 {
				group = "system"
			}
			if p.Window {
				group = "app"
			}
			if p.Hung {
				group = "not responding"
			}
			prefix := ""
			if o.tree {
				prefix = strings.Repeat("  ", min(7, depth))
				if len(children[p.PID]) > 0 {
					if o.collapsed[p.ident] && o.filter == "" {
						prefix += "+ "
					} else {
						prefix += "− "
					}
				} else if depth > 0 {
					prefix += "└ "
				}
			}
			if !o.onlyApps || p.Window {
				_, line := formatProcess(p, prefix, width, o.page == details)
				add(pidKey(p), line, p.Name+" "+group+fmt.Sprintf(" sid:%d ppid:%d", p.Session, p.Parent), p)
			}
			if o.tree && (!o.collapsed[p.ident] || o.filter != "") {
				for _, q := range children[p.PID] {
					visit(q, depth+1)
				}
			}
		}
		if o.tree {
			for _, p := range roots {
				visit(p, 0)
			}
		} else {
			for _, p := range ordered {
				visit(p, 0)
			}
		}
	case activity:
		head = "Image                     Live    CPU time      Read    Write  Peak WS   Last seen"
		hist := slices.Clone(v.History)
		slices.SortFunc(hist, func(a, b history) int {
			if a.Ticks != b.Ticks {
				return cmp.Compare(b.Ticks, a.Ticks)
			}
			return strings.Compare(a.Name, b.Name)
		})
		for _, h := range hist {
			add(h.Name, fmt.Sprintf("%s %4d  %10s  %8s %8s %8s   %s", desk.Fit(clean(h.Name), 25), h.Active, duration(h.Ticks), size(uint64(h.Read)), size(uint64(h.Write)), size(h.Peak), h.Last.Format("15:04:05")), h.Name, h)
		}
	case startup:
		head = "Status     Source     Name                            Program"
		for _, r := range v.Startup {
			add(r.Source+":"+r.Name, fmt.Sprintf("%-10s %-10s %s %s", r.Status, r.Source, desk.Fit(clean(r.Name), 31), r.Program), r.Name, r)
		}
	case users:
		head = " ID  Session       Status         Tasks     CPU      RAM   User"
		for _, r := range v.Users {
			var count int
			var cpu float64
			var ram uint64
			for _, p := range v.Procs {
				if p.Session == r.ID {
					count++
					cpu += p.CPU
					ram += p.Working
				}
			}
			add(fmt.Sprint(r.ID), fmt.Sprintf("%3d  %-13s %-13s %6d %7s %8s   %s", r.ID, r.Station, r.State, count, pct(cpu), size(ram), r.Name), "", r)
		}
	case servicesPage:
		head = "   PID State      Service                       Display name"
		for _, r := range v.Services {
			add(r.Name, fmt.Sprintf("%6d %-10s %s %s", r.PID, r.State, desk.Fit(clean(r.Name), 29), r.Label), r.Name, r)
		}
	case portsPage:
		head = " Port Proto State      Count     PID  Image                   Local address"
		port, err := strconv.ParseUint(o.filter, 10, 16)
		for _, r := range v.Ports {
			if err == nil && r.Port != uint16(port) {
				continue
			}
			n := processName(v, r.PID)
			add(fmt.Sprintf("%s:%s:%d:%d:%s", r.Proto, r.Address, r.Port, r.PID, r.State), fmt.Sprintf("%5d %-5s %-10s%6d %7d  %s %s", r.Port, r.Proto, r.State, r.Count, r.PID, desk.Fit(clean(n), 23), r.Address), n, r)
		}
	case performance:
		head = "Resource          Live utilization / throughput"
		line := func(name, val string) { add(name, desk.Fit(clean(name), 18)+val, name, nil) }
		if v.CPUModel != "" {
			line("Processor", clean(v.CPUModel))
		}
		line("CPU", fmt.Sprintf("%s  %s  %d logical CPUs", meter(v.CPU, 18), pct(v.CPU), len(v.Cores)))
		if v.PhysicalCores > 0 {
			line("CPU topology", fmt.Sprintf("Sockets %d   Physical cores %d   Logical %d", v.Sockets, v.PhysicalCores, len(v.Cores)))
		}
		clock := ""
		if v.MHz > 0 {
			clock = fmt.Sprintf("   %.2f GHz", v.MHz/1000)
		}
		line("Kernel CPU", pct(v.KernelPct)+clock)
		line("Memory", fmt.Sprintf("%s  %s  %s / %s", meter(v.memPct(), 18), pct(v.memPct()), size(v.Total-v.Available), size(v.Total)))
		if v.InstalledRAM > 0 {
			line("Memory installed", size(v.InstalledRAM)+"   available "+size(v.Available))
		}
		line("Commit", size(v.Commit)+" / "+size(v.Limit))
		if v.CommitPeak > 0 {
			line("Cache / peak", size(v.Cached)+" cache · "+size(v.CommitPeak)+" peak commit")
			line("Kernel pools", size(v.KernelPaged)+" paged · "+size(v.KernelNonpaged)+" nonpaged")
		}
		line("GPU · busiest", meter(v.GPU, 18)+"  "+pct(v.GPU))
		if v.Dedicated+v.Shared > 0 {
			line("GPU memory", size(v.Dedicated)+" dedicated · "+size(v.Shared)+" shared")
		}
		line("Windows", fmt.Sprintf("%d processes · %d threads · %d handles", len(v.Procs), v.Threads, v.Handles))
		line("Uptime", duration(int64(v.Uptime)*1e7))
		for _, d := range v.Disks {
			stats := pct(d.Busy) + "   ↓ " + rate(d.Read) + "   ↑ " + rate(d.Write)
			if d.LatencyMS >= 0 {
				stats += fmt.Sprintf("   %.2f ms", d.LatencyMS)
			}
			if d.Queue >= 0 {
				stats += fmt.Sprintf("   queue %.0f", d.Queue)
			}
			line("Disk "+d.Name, stats)
		}
		if len(v.Disks) == 0 {
			line("Disk", "—")
		}
		for _, a := range v.Adapters {
			line("Net "+a.Name, fmt.Sprintf("↓ %8s   ↑ %8s   received %s  sent %s", rate(a.Down), rate(a.Up), size(a.RX), size(a.TX)))
			stats := fmt.Sprintf("↓%s ↑%s Mbps   errors %d   drops %d", mbps(a.ReceiveBits), mbps(a.TransmitBits), a.Errors, a.Drops)
			if !a.Physical {
				stats += "   virtual"
			}
			line("Link "+a.Name, stats)
		}
		for _, e := range v.Engines {
			line(fmt.Sprintf("GPU %d.%d", e.Adapter, e.Index), meter(e.Busy, 12)+"   "+pct(e.Busy)+"   "+e.Kind)
		}
		for i, x := range v.Cores {
			line(fmt.Sprintf("CPU %02d", i), meter(x, min(35, max(6, width-30)))+"  "+pct(x))
		}
	}
	return head, rows
}
