package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"strings"
	"time"
	"unsafe"
)

var adv = windows.NewLazySystemDLL("advapi32.dll")
var openWait = adv.NewProc("OpenThreadWaitChainSession")
var closeWait = adv.NewProc("CloseThreadWaitChainSession")
var getWait = adv.NewProc("GetThreadWaitChain")

// WAITCHAIN_NODE_INFO has a 272-byte union. Do not read private lock names.
type waitNode struct {
	Kind, State              uint32
	PID, TID, Wait, Switches uint32
	_                        [32]uint64
}

func waits(p proc, demo bool) ([]string, error) {
	if demo {
		return []string{"Demo · wait chains require a live process"}, nil
	}
	h, e := checked(p, 0)
	if e != nil {
		return nil, e
	}
	defer windows.CloseHandle(h)
	snap, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if e != nil {
		return nil, e
	}
	defer windows.CloseHandle(snap)
	session, _, e := openWait.Call(0, 0)
	if session == 0 {
		return nil, e
	}
	defer closeWait.Call(session)
	var t windows.ThreadEntry32
	t.Size = uint32(unsafe.Sizeof(t))
	lines := []string{fmt.Sprintf("Wait chains · %s · PID %d", clean(p.Name), p.PID)}
	scanned, skipped := 0, 0
	deadline := time.Now().Add(4 * time.Second)
	for e = windows.Thread32First(snap, &t); e == nil; e = windows.Thread32Next(snap, &t) {
		if t.OwnerProcessID != p.PID {
			continue
		}
		if time.Now().After(deadline) {
			lines = append(lines, "Time limit · partial result")
			break
		}
		var nodes [16]waitNode
		n := uint32(len(nodes))
		var cycle uint32
		ok, _, _ := getWait.Call(session, 0, 1, uintptr(t.ThreadID), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&nodes[0])), uintptr(unsafe.Pointer(&cycle)))
		if ok == 0 || n == 0 || n > 16 || nodes[0].PID != p.PID {
			skipped++
			continue
		}
		scanned++
		if n == 1 && nodes[0].State == 2 {
			continue
		}
		var path []string
		for _, x := range nodes[:n] {
			name := label([]string{"?", "critical section", "send message", "mutex", "ALPC", "COM", "thread wait", "process wait", "thread", "COM activation", "unknown", "socket", "SMB"}, x.Kind)
			if x.Kind == 8 {
				name = fmt.Sprintf("PID %d/TID %d", x.PID, x.TID)
			}
			state := label([]string{"?", "no access", "running", "blocked", "PID only", "PID only", "owned", "unowned", "abandoned", "unknown", "error"}, x.State)
			path = append(path, name+" ("+state+")")
		}
		if cycle != 0 {
			path = append(path, "CYCLE")
		}
		lines = append(lines, strings.Join(path, " → "))
	}
	if e != nil && e != windows.ERROR_NO_MORE_FILES {
		return nil, e
	}
	lines = append(lines, fmt.Sprintf("%d threads checked · %d unavailable · running threads omitted", scanned, skipped))
	return lines, nil
}
