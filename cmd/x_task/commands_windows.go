package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type pending struct {
	label string
	call  func() error
}

func processTarget(v snapshot, i any) (proc, bool) {
	var pid uint32
	var born int64
	switch t := i.(type) {
	case proc:
		pid, born = t.PID, t.Born
	case socket:
		pid, born = t.PID, t.ownerBorn
	case service:
		pid, born = t.PID, t.ownerBorn
	default:
		return proc{}, false
	}
	p, ok := findProcess(v, pid)
	if !ok || pid == 0 || born <= 0 || p.Born != born {
		return proc{}, false
	}
	return p, true
}
func pidTarget(v snapshot, word string) (proc, error) {
	pid, e := strconv.ParseUint(word, 10, 32)
	if e != nil {
		return proc{}, errors.New("use a numeric PID")
	}
	p, ok := findProcess(v, uint32(pid))
	if !ok {
		return proc{}, errors.New("PID unavailable in this snapshot")
	}
	return p, nil
}
func unique(v snapshot, page int, key string) (any, error) {
	var found any
	switch page {
	case startup:
		for _, r := range v.Startup {
			if strings.EqualFold(r.Name, key) || strings.EqualFold(r.Source+":"+r.Name, key) {
				if found != nil {
					return nil, errors.New("use Source:Name to distinguish startup entries")
				}
				found = r
			}
		}
	case servicesPage:
		for _, r := range v.Services {
			if strings.EqualFold(r.Name, key) {
				found = r
			}
		}
	case users:
		for _, r := range v.Users {
			if fmt.Sprint(r.ID) == key {
				found = r
			}
		}
	}
	if found == nil {
		return nil, errors.New("no exact match")
	}
	return found, nil
}
func descendants(v snapshot, p proc) []proc {
	_, children := hierarchy(v.Procs)
	var list []proc
	seen := map[ident]bool{}
	var visit func(proc)
	visit = func(x proc) {
		if seen[x.ident] {
			return
		}
		seen[x.ident] = true
		for _, c := range children[x.PID] {
			visit(c)
		}
		list = append(list, x)
	}
	visit(p)
	return list
}
func plan(v snapshot, line string, selected any) (pending, error) {
	invalid := func(msg string) (pending, error) { return pending{}, errors.New(msg) }
	f := strings.Fields(line)
	if len(f) == 0 {
		return invalid("type help for commands")
	}
	verb := strings.ToLower(f[0])
	args := f[1:]
	action := func(label string, call func() error) (pending, error) { return pending{clean(label), call}, nil }
	switch verb {
	case "run":
		program := strings.TrimSpace(strings.TrimSpace(line)[len(f[0]):])
		if program == "" {
			return invalid("run PROGRAM [ARGS]")
		}
		return action("Launch "+program, func() error { return runProgram(program) })
	case "native", "resmon", "startup-settings", "services-console":
		if len(args) != 0 {
			return invalid("unexpected argument")
		}
		return action("Open Windows "+verb, func() error {
			switch verb {
			case "native":
				return startTool("Taskmgr.exe")
			case "resmon":
				return startTool("resmon.exe")
			case "startup-settings":
				return startTool("explorer.exe", "ms-settings:startupapps")
			default:
				return startTool("mmc.exe", "services.msc")
			}
		})
	case "service", "svc", "startup", "user":
		if len(args) == 0 {
			return invalid("specify an action")
		}
		op := strings.ToLower(args[0])
		page := map[string]int{"service": servicesPage, "svc": servicesPage, "user": users, "startup": startup}[verb]
		if len(args) > 1 {
			key := strings.Trim(strings.Join(args[1:], " "), `"`)
			x, e := unique(v, page, key)
			if e != nil {
				return pending{}, e
			}
			selected = x
		}
		switch page {
		case servicesPage:
			r, ok := selected.(service)
			if !ok || !slices.Contains([]string{"start", "stop", "restart", "pause", "continue"}, op) {
				return invalid("service start|stop|restart|pause|continue NAME")
			}
			return action(fmt.Sprintf("%s service %s · %s · PID %d", op, r.Name, r.State, r.PID), func() error { return serviceAction(r, op) })
		case startup:
			r, ok := selected.(entry)
			if !ok || (op != "enable" && op != "disable") {
				return invalid("startup enable|disable [SOURCE:]NAME")
			}
			return action(op+" startup "+r.Source+":"+r.Name, func() error { return startupChange(r, op == "enable") })
		case users:
			r, ok := selected.(session)
			if !ok || (op != "disconnect" && op != "signout") {
				return invalid("user disconnect|signout SESSION_ID")
			}
			return action(fmt.Sprintf("%s %s · session %d · unsaved work at risk", op, r.Name, r.ID), func() error { return sessionAction(r, op) })
		}
	}
	choices := []string{"end", "endtree", "priority", "affinity", "eco", "switch", "close", "minimize", "maximize", "restore", "location", "properties"}
	if !slices.Contains(choices, verb) {
		return invalid("unknown action · help")
	}
	value := ""
	if verb == "priority" || verb == "affinity" || verb == "eco" {
		if len(args) == 0 {
			return invalid("expected value after [PID]")
		}
		value = strings.ToLower(args[len(args)-1])
		args = args[:len(args)-1]
		if verb == "priority" && priorityNames[value] == 0 {
			return invalid("priority [PID] idle|below|normal|above|high")
		}
		if verb == "affinity" {
			if n, e := strconv.ParseUint(value, 0, 64); e != nil || n == 0 {
				return invalid("affinity [PID] 0x3")
			}
		}
		if verb == "eco" && value != "on" && value != "off" {
			return invalid("eco [PID] on|off")
		}
	}
	if len(args) > 1 {
		return invalid("expected a single PID")
	}
	p, ok := processTarget(v, selected)
	if len(args) == 1 {
		var e error
		p, e = pidTarget(v, args[0])
		if e != nil {
			return pending{}, e
		}
		ok = true
	}
	if !ok {
		return invalid("select a process or specify a PID")
	}
	name := fmt.Sprintf("%s %s · PID %d · %s", verb, p.Name, p.PID, stamp(p.Born))
	if value != "" {
		name += " → " + value
	}
	if verb == "endtree" {
		list := descendants(v, p)
		for _, t := range list {
			if self(t.PID) || t.Session == 0 || t.PID <= 4 {
				return invalid("process tree contains self or a system process")
			}
		}
		return action(fmt.Sprintf("%s · %d processes · unsaved work lost", name, len(list)), func() error {
			for i, t := range list {
				if e := controlProcess(t, "end", ""); e != nil {
					return fmt.Errorf("ended %d/%d · %w", i, len(list), e)
				}
			}
			return nil
		})
	}
	if verb == "end" {
		name += " · unsaved work lost"
	}
	return action(name, func() error { return controlProcess(p, verb, value) })
}
func describe(v snapshot, item any, demo bool) []string {
	var out []string
	put := func(label string, value any) {
		out = append(out, fmt.Sprintf("%-15s %s", label, clean(fmt.Sprint(value))))
	}
	switch r := item.(type) {
	case proc:
		put("Image", r.Name)
		put("PID", fmt.Sprintf("%d   parent %d · %s", r.PID, r.Parent, processName(v, r.Parent)))
		put("Start", stamp(r.Born))
		put("Session", r.Session)
		if !demo {
			d, e := inspect(r)
			if e != nil {
				put("Details", e)
			} else {
				put("Owner", d.Owner)
				put("Path", d.Path)
				put("Architecture", d.Architecture)
				put("Priority", d.Priority)
				put("Affinity", d.Affinity)
				put("Power", d.Efficiency)
			}
		}
		put("CPU", pct(r.CPU)+"   total "+duration(r.Ticks))
		put("Threads", fmt.Sprintf("%d   handles %d   page faults %d", r.Threads, r.Handles, r.Faults))
		put("Working set", size(r.Working)+"  private "+size(r.Private)+"  peak "+size(r.Peak))
		put("Commit", size(r.Commit)+"   virtual "+size(r.Virtual))
		put("GPU", pct(r.GPU)+"   dedicated "+size(r.VRAM))
		put("Read", rate(r.ReadRate)+"   total "+size(uint64(r.Read)))
		put("Write", rate(r.WriteRate)+"   total "+size(uint64(r.Write)))
		if r.Window {
			put("Window", map[bool]string{true: "not responding", false: "responding"}[r.Hung])
		}
		for _, s := range v.Services {
			if s.PID == r.PID && s.ownerBorn == r.Born {
				put("Service", s.Name+" · "+s.State)
			}
		}
		count := 0
		for _, s := range v.Ports {
			if s.PID == r.PID && s.ownerBorn == r.Born {
				if count < 18 {
					put(s.Proto, fmt.Sprintf("%s:%d %s ×%d", s.Address, s.Port, s.State, s.Count))
				}
				count++
			}
		}
		if count > 18 {
			put("Port groups", fmt.Sprintf("%d · cd ports", count))
		}
	case service:
		put("Service", r.Name)
		put("Display name", r.Label)
		put("State", r.State)
		put("PID", r.PID)
		put("Actions", "service start|stop|restart|pause|continue")
		if p, ok := processTarget(v, r); ok {
			out = append(out, describe(v, p, demo)...)
		}
	case socket:
		put("Port", fmt.Sprintf("%s %s:%d", r.Proto, r.Address, r.Port))
		put("State", r.State)
		put("Count", r.Count)
		put("Owner PID", r.PID)
		if p, ok := processTarget(v, r); ok {
			out = append(out, describe(v, p, demo)...)
		}
	case entry:
		put("Startup", r.Name)
		put("Scope", r.Source)
		put("Program", r.Program)
		put("Status", r.Status)
		put("Actions", "startup enable|disable · startup-settings")
	case session:
		put("User", r.Name)
		put("Session", r.ID)
		put("State", r.State)
		put("Actions", "user disconnect|signout")
		for _, p := range v.Procs {
			if p.Session == r.ID {
				put(fmt.Sprint(p.PID), p.Name+"  "+size(p.Working))
			}
		}
	case history:
		put("Image", r.Name)
		put("Live", r.Active)
		put("CPU time", duration(r.Ticks))
		put("Read", size(uint64(r.Read)))
		put("Write", size(uint64(r.Write)))
		put("Peak WS", size(r.Peak))
		put("Last seen", r.Last.Format(time.DateTime))
	}
	return out
}
