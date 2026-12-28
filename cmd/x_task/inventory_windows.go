package main

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"

	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type service struct {
	Name, Label, State string
	PID                uint32
	ownerBorn          int64
}
type session struct {
	ID                   uint32
	Name, Station, State string
}
type entry struct {
	Name, Source, Status, Program string
	run, approval, path           string
	root                          registry.Key
	original                      []byte
	target                        string
}
type socket struct {
	Proto, Address, State string
	Port                  uint16
	PID                   uint32
	Count                 int
	ownerBorn             int64
}

func label(a []string, i uint32) string {
	if int(i) < len(a) {
		return a[i]
	}
	return fmt.Sprint(i)
}
func services() ([]service, error) {
	sc, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(sc)
	var need, count, resume uint32
	b := make([]byte, 256<<10)
	var out []service
	for {
		e := windows.EnumServicesStatusEx(sc, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_STATE_ALL, &b[0], uint32(len(b)), &need, &count, &resume, nil)
		if e != nil && e != windows.ERROR_MORE_DATA {
			return out, e
		}
		for _, r := range unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&b[0])), count) {
			st := r.ServiceStatusProcess
			out = append(out, service{Name: windows.UTF16PtrToString(r.ServiceName), Label: windows.UTF16PtrToString(r.DisplayName), State: stateName(st.CurrentState), PID: st.ProcessId})
		}
		if e == nil {
			return out, nil
		}
		if count == 0 {
			return out, e
		}
	}
}

var wts = windows.NewLazySystemDLL("wtsapi32.dll")
var queryUser = wts.NewProc("WTSQuerySessionInformationW")

func sessions() ([]session, error) {
	var base *windows.WTS_SESSION_INFO
	var count uint32
	if e := windows.WTSEnumerateSessions(0, 0, 1, &base, &count); e != nil {
		return nil, e
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(base)))
	var rows []session
	for _, it := range unsafe.Slice(base, count) {
		var user *uint16
		var size uint32
		name := ""
		if ok, _, _ := queryUser.Call(0, uintptr(it.SessionID), 5, uintptr(unsafe.Pointer(&user)), uintptr(unsafe.Pointer(&size))); ok != 0 && user != nil {
			name = windows.UTF16PtrToString(user)
			windows.WTSFreeMemory(uintptr(unsafe.Pointer(user)))
		}
		if name == "" {
			continue
		}
		rows = append(rows, session{it.SessionID, name, windows.UTF16PtrToString(it.WindowStationName), label([]string{"active", "connected", "query", "shadow", "disconnected", "idle", "listen", "reset", "down", "init"}, it.State)})
	}
	return rows, nil
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const approvalBase = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\`

func (r entry) approvalBytes() ([]byte, error) {
	k, e := registry.OpenKey(r.root, approvalBase+r.approval, registry.QUERY_VALUE)
	if e == registry.ErrNotExist {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer k.Close()
	b, _, e := k.GetBinaryValue(r.Name)
	if e == registry.ErrNotExist {
		return nil, nil
	}
	return b, e
}
func (r *entry) readState() {
	b, e := r.approvalBytes()
	r.original = b
	switch {
	case e != nil:
		r.Status = "unknown"
	case len(b) == 0 || b[0] == 2 || b[0] == 6:
		r.Status = "enabled"
	case b[0] == 3 || b[0] == 7:
		r.Status = "disabled"
	default:
		r.Status = "managed"
	}
}
func startupEntries() ([]entry, error) {
	var rows []entry
	var problems []error
	for _, spec := range []struct {
		root                 registry.Key
		name, path, approval string
	}{
		{registry.CURRENT_USER, "User", runKey, "Run"},
		{registry.LOCAL_MACHINE, "Machine", runKey, "Run"},
		{registry.LOCAL_MACHINE, "Machine32", `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`, "Run32"},
	} {
		k, e := registry.OpenKey(spec.root, spec.path, registry.QUERY_VALUE)
		if e == registry.ErrNotExist {
			continue
		}
		if e != nil {
			problems = append(problems, e)
			continue
		}
		names, e := k.ReadValueNames(-1)
		if e != nil {
			problems = append(problems, e)
		}
		for _, name := range names {
			cmd, _, e := k.GetStringValue(name)
			if e != nil || cmd == "" {
				continue
			}
			r := entry{Name: name, Source: spec.name, root: spec.root, run: spec.path, approval: spec.approval, target: cmd}
			if fields, e := windows.DecomposeCommandLine(cmd); e == nil && len(fields) > 0 {
				r.Program = filepath.Base(fields[0])
			}
			r.readState()
			rows = append(rows, r)
		}
		k.Close()
	}
	for _, f := range []struct {
		id   *windows.KNOWNFOLDERID
		name string
		root registry.Key
	}{{windows.FOLDERID_Startup, "Folder", registry.CURRENT_USER}, {windows.FOLDERID_CommonStartup, "AllFolder", registry.LOCAL_MACHINE}} {
		dir, e := windows.KnownFolderPath(f.id, 0)
		if e != nil {
			problems = append(problems, e)
			continue
		}
		list, e := os.ReadDir(dir)
		if e != nil && !os.IsNotExist(e) {
			problems = append(problems, e)
		}
		for _, item := range list {
			if item.IsDir() || strings.EqualFold(item.Name(), "desktop.ini") {
				continue
			}
			r := entry{Name: item.Name(), Program: item.Name(), Source: f.name, root: f.root, approval: "StartupFolder", path: filepath.Join(dir, item.Name())}
			if info, e := item.Info(); e == nil {
				r.target = fmt.Sprint(info.Size(), info.ModTime().UnixNano())
			}
			r.readState()
			rows = append(rows, r)
		}
	}
	slices.SortFunc(rows, func(a, b entry) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return rows, errors.Join(problems...)
}

var iphlp = windows.NewLazySystemDLL("iphlpapi.dll")
var tcpTable = iphlp.NewProc("GetExtendedTcpTable")
var udpTable = iphlp.NewProc("GetExtendedUdpTable")

func ports() ([]socket, error) {
	var out []socket
	var problems []error
	for _, t := range []struct {
		fn                             *windows.LazyProc
		af, level                      uintptr
		proto                          string
		stride, addr, port, pid, state int
	}{
		{tcpTable, windows.AF_INET, 5, "TCP", 24, 4, 8, 20, 0},
		{tcpTable, windows.AF_INET6, 5, "TCP6", 56, 0, 20, 52, 48},
		{udpTable, windows.AF_INET, 1, "UDP", 12, 0, 4, 8, -1},
		{udpTable, windows.AF_INET6, 1, "UDP6", 28, 0, 20, 24, -1},
	} {
		var size uint32
		var b []byte
		var rc uintptr
		for range 4 {
			var p uintptr
			if size > 32<<20 {
				break
			}
			if size > 0 {
				b = make([]byte, size)
				p = uintptr(unsafe.Pointer(&b[0]))
			}
			rc, _, _ = t.fn.Call(p, uintptr(unsafe.Pointer(&size)), 0, t.af, t.level, 0)
			if rc != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
				break
			}
		}
		if rc != 0 || len(b) < 4 {
			problems = append(problems, fmt.Errorf("%s %d", t.proto, rc))
			continue
		}
		count := int(binary.LittleEndian.Uint32(b))
		b = b[4:]
		if count > len(b)/t.stride {
			problems = append(problems, errors.New("socket table changed"))
			continue
		}
		for range count {
			row := b[:t.stride]
			b = b[t.stride:]
			n := 4
			if t.af == windows.AF_INET6 {
				n = 16
			}
			ip, _ := netip.AddrFromSlice(row[t.addr : t.addr+n])
			st := "bound"
			if t.state >= 0 {
				st = label([]string{"?", "closed", "listen", "syn-sent", "syn-recv", "connected", "fin-wait1", "fin-wait2", "close-wait", "closing", "last-ack", "time-wait", "delete"}, binary.LittleEndian.Uint32(row[t.state:]))
				if st == "time-wait" || st == "closed" {
					continue
				}
			}
			out = append(out, socket{Proto: t.proto, Address: ip.String(), State: st, Port: binary.BigEndian.Uint16(row[t.port:]), PID: binary.LittleEndian.Uint32(row[t.pid:])})
		}
	}
	return groupSockets(out), errors.Join(problems...)
}

// This view lists local owners, not remote endpoints. Several connections
// to one proxy would otherwise look like competing listeners on its port.
func groupSockets(all []socket) []socket {
	index := make(map[socket]int)
	var groups []socket
	for _, s := range all {
		count := max(s.Count, 1)
		s.Count = 0
		if i, ok := index[s]; ok {
			groups[i].Count += count
			continue
		}
		index[s] = len(groups)
		s.Count = count
		groups = append(groups, s)
	}
	rank := func(s string) int {
		switch s {
		case "listen":
			return 0
		case "bound":
			return 1
		}
		return 2
	}
	slices.SortFunc(groups, func(a, b socket) int {
		return cmp.Or(cmp.Compare(a.Port, b.Port), cmp.Compare(rank(a.State), rank(b.State)), cmp.Compare(a.Proto, b.Proto), cmp.Compare(a.Address, b.Address), cmp.Compare(a.PID, b.PID), cmp.Compare(a.State, b.State))
	})
	return groups
}

// EnumWindows is synchronous. Pass one per-call index to a single cached callback.
var windowsCallback = windows.NewCallback(func(hwnd uintptr, data unsafe.Pointer) uintptr {
	var pid uint32
	if !windows.IsWindowVisible(windows.HWND(hwnd)) {
		return 1
	}
	if owner, _, _ := windowOwner.Call(hwnd, 4); owner != 0 {
		return 1
	}
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	p := (*(*map[uint32]*proc)(data))[pid]
	if p == nil {
		return 1
	}
	var cloaked uint32
	dwmAttribute.Call(hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	if cloaked != 0 {
		return 1
	}
	h, _, _ := hungWindow.Call(hwnd)
	if p.hwnd == 0 || h != 0 {
		p.hwnd = hwnd
	}
	p.Window = true
	p.Hung = p.Hung || h != 0
	return 1
})

func windowsFor(ps []proc) {
	ix := map[uint32]*proc{}
	for i := range ps {
		ix[ps[i].PID] = &ps[i]
	}
	windows.EnumWindows(windowsCallback, unsafe.Pointer(&ix))
}

func stateName(n uint32) string {
	return label([]string{"?", "stopped", "starting", "stopping", "running", "resuming", "pausing", "paused"}, n)
}
