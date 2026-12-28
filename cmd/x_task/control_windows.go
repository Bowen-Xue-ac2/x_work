package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

var expired = errors.New("目标已变化，刷新后重试")
var restricted = errors.New("当前权限不允许操作该目标")
var critical = kernel.NewProc("IsProcessCritical")
var affinity = kernel.NewProc("GetProcessAffinityMask")
var setAffinity = kernel.NewProc("SetProcessAffinityMask")
var setInfo = kernel.NewProc("SetProcessInformation")
var getInfo = kernel.NewProc("GetProcessInformation")
var postMessage = user32.NewProc("PostMessageW")
var showWindow = user32.NewProc("ShowWindowAsync")
var restoreWindow = user32.NewProc("IsIconic")
var foreground = user32.NewProc("SetForegroundWindow")

type processInfo struct{ Path, Owner, Architecture, Priority, Affinity, Efficiency string }

func born(t windows.Filetime) int64 { return int64(t.HighDateTime)<<32 | int64(t.LowDateTime) }
func checked(p proc, rights uint32) (windows.Handle, error) {
	if p.PID == 0 || p.Born == 0 {
		return 0, restricted
	}
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|rights, false, p.PID)
	if e != nil {
		return 0, e
	}
	var start, end, k, u windows.Filetime
	if e = windows.GetProcessTimes(h, &start, &end, &k, &u); e != nil || born(start) != p.Born || born(end) != 0 {
		windows.CloseHandle(h)
		if e != nil {
			return 0, e
		}
		return 0, expired
	}
	return h, nil
}

var priorityNames = map[string]uint32{"idle": windows.IDLE_PRIORITY_CLASS, "below": windows.BELOW_NORMAL_PRIORITY_CLASS, "normal": windows.NORMAL_PRIORITY_CLASS, "above": windows.ABOVE_NORMAL_PRIORITY_CLASS, "high": windows.HIGH_PRIORITY_CLASS}

func className(c uint32) string {
	for n, v := range priorityNames {
		if v == c {
			return n
		}
	}
	if c == windows.REALTIME_PRIORITY_CLASS {
		return "realtime"
	}
	return "unknown"
}

type power struct{ Version, Mask, State uint32 }

func inspect(p proc) (processInfo, error) {
	var d processInfo
	h, e := checked(p, 0)
	if e != nil {
		return d, e
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
		d.Path = windows.UTF16ToString(buf[:n])
	}
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) == nil {
		defer token.Close()
		if t, e := token.GetTokenUser(); e == nil {
			if name, domain, _, e := t.User.Sid.LookupAccount(""); e == nil {
				d.Owner = strings.TrimPrefix(domain+`\`+name, `\`)
			}
		}
	}
	var machine, native uint16
	if windows.IsWow64Process2(h, &machine, &native) == nil {
		if machine == 0 {
			machine = native
		}
		d.Architecture = map[uint16]string{0x8664: "x64", 0x14c: "x86", 0xaa64: "arm64"}[machine]
	}
	c, _ := windows.GetPriorityClass(h)
	d.Priority = className(c)
	var mask, system uintptr
	if ok, _, _ := affinity.Call(uintptr(h), uintptr(unsafe.Pointer(&mask)), uintptr(unsafe.Pointer(&system))); ok != 0 {
		d.Affinity = fmt.Sprintf("0x%x / 0x%x", mask, system)
	}
	cfg := power{Version: 1}
	if ok, _, _ := getInfo.Call(uintptr(h), 4, uintptr(unsafe.Pointer(&cfg)), unsafe.Sizeof(cfg)); ok != 0 {
		d.Efficiency = "system"
		if cfg.Mask&1 != 0 {
			d.Efficiency = map[bool]string{true: "EcoQoS", false: "performance"}[cfg.State&1 != 0]
		}
	}
	return d, nil
}
func protect(p proc, h windows.Handle) error {
	if p.PID <= 4 || self(p.PID) || p.Session == 0 {
		return restricted
	}
	var x int32
	ok, _, e := critical.Call(uintptr(h), uintptr(unsafe.Pointer(&x)))
	if ok == 0 {
		return e
	}
	if x != 0 {
		return restricted
	}
	return nil
}
func controlProcess(p proc, verb, value string) error {
	rights := uint32(0)
	switch verb {
	case "end":
		rights = windows.PROCESS_TERMINATE
	case "priority", "affinity", "eco":
		rights = windows.PROCESS_SET_INFORMATION
	case "switch", "minimize", "maximize", "restore", "close", "location", "properties":
	default:
		return errors.New("unknown process action")
	}
	h, e := checked(p, rights)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	if verb == "location" || verb == "properties" {
		d, e := inspect(p)
		if e != nil {
			return e
		}
		if !filepath.IsAbs(d.Path) {
			return restricted
		}
		if verb == "properties" {
			return properties(d.Path)
		}
		return startTool("explorer.exe", "/select,"+d.Path)
	}
	if e = protect(p, h); e != nil {
		return e
	}
	switch verb {
	case "end":
		return windows.TerminateProcess(h, 1)
	case "priority":
		c, ok := priorityNames[value]
		if !ok {
			return errors.New("priority idle|below|normal|above|high")
		}
		return windows.SetPriorityClass(h, c)
	case "affinity":
		mask, e := strconv.ParseUint(value, 0, 64)
		if e != nil || mask == 0 {
			return errors.New("use a nonzero CPU mask, e.g. 0x3")
		}
		var cur, sys uintptr
		if ok, _, err := affinity.Call(uintptr(h), uintptr(unsafe.Pointer(&cur)), uintptr(unsafe.Pointer(&sys))); ok == 0 {
			return err
		}
		if uintptr(mask)&^sys != 0 {
			return fmt.Errorf("CPU mask must fit 0x%x", sys)
		}
		if ok, _, err := setAffinity.Call(uintptr(h), uintptr(mask)); ok == 0 {
			return err
		}
		return nil
	case "eco":
		cfg := power{Version: 1}
		if value == "on" {
			cfg.Mask = 1
			cfg.State = 1
		} else if value != "off" {
			return errors.New("eco on|off")
		}
		if ok, _, err := setInfo.Call(uintptr(h), 4, uintptr(unsafe.Pointer(&cfg)), unsafe.Sizeof(cfg)); ok == 0 {
			return err
		}
		return nil
	}
	var pid uint32
	if p.hwnd == 0 {
		return errors.New("no visible window")
	}
	windows.GetWindowThreadProcessId(windows.HWND(p.hwnd), &pid)
	if pid != p.PID {
		return expired
	}
	switch verb {
	case "close":
		if ok, _, err := postMessage.Call(p.hwnd, 0x10, 0, 0); ok == 0 {
			return err
		}
	case "switch":
		if yes, _, _ := restoreWindow.Call(p.hwnd); yes != 0 {
			showWindow.Call(p.hwnd, 9)
		}
		if ok, _, _ := foreground.Call(p.hwnd); ok == 0 {
			return errors.New("Windows denied foreground focus")
		}
	default:
		showWindow.Call(p.hwnd, map[string]uintptr{"minimize": 6, "maximize": 3, "restore": 9}[verb])
	}
	return nil
}
func properties(path string) error {
	// SHObjectProperties uses the shell's file properties sheet; never opens the executable.
	f := windows.NewLazySystemDLL("shell32.dll").NewProc("SHObjectProperties")
	if f.Find() != nil {
		return errors.New("properties sheet unavailable")
	}
	name, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	if r, _, _ := f.Call(0, 2, uintptr(unsafe.Pointer(name)), 0); r == 0 {
		return errors.New("cannot show properties")
	}
	return nil
}
func startTool(name string, args ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	if name == "explorer.exe" {
		dir, err = windows.GetWindowsDirectory()
		if err != nil {
			return err
		}
	}
	cmd := exec.Command(filepath.Join(dir, name), args...)
	if err = cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
func runProgram(line string) error {
	fields, e := windows.DecomposeCommandLine(line)
	if e != nil || len(fields) == 0 || fields[0] == "" {
		return errors.New("run PROGRAM [ARGS]")
	}
	exe, e := exec.LookPath(fields[0])
	if e != nil {
		return e
	}
	if !strings.EqualFold(filepath.Ext(exe), ".exe") {
		return errors.New("select an executable (.exe)")
	}
	c := exec.Command(exe, fields[1:]...)
	if e = c.Start(); e != nil {
		return e
	}
	return c.Process.Release()
}
func serviceAction(row service, op string) error {
	sc, e := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if e != nil {
		return e
	}
	defer windows.CloseServiceHandle(sc)
	access := uint32(windows.SERVICE_QUERY_STATUS)
	switch op {
	case "start":
		access |= windows.SERVICE_START
	case "stop":
		access |= windows.SERVICE_STOP
	case "restart":
		access |= windows.SERVICE_START | windows.SERVICE_STOP
	case "pause", "continue":
		access |= windows.SERVICE_PAUSE_CONTINUE
	default:
		return errors.New("start|stop|restart|pause|continue")
	}
	h, e := windows.OpenService(sc, windows.StringToUTF16Ptr(row.Name), access)
	if e != nil {
		return e
	}
	s := mgr.Service{Name: row.Name, Handle: h}
	defer s.Close()
	state, e := s.Query()
	if e != nil {
		return e
	}
	if state.ProcessId != row.PID || row.State != stateName(uint32(state.State)) {
		return expired
	}
	if row.PID != 0 && row.ownerBorn != 0 {
		owner, err := checked(proc{ident: ident{row.PID, row.ownerBorn}}, 0)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(owner)
	}
	wait := func(want svc.State) error {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			st, e := s.Query()
			if e != nil {
				return e
			}
			if st.State == want {
				return nil
			}
			time.Sleep(200 * time.Millisecond)
		}
		return errors.New("service operation timed out; check state")
	}
	if op == "pause" || op == "continue" {
		signal, dest := svc.Pause, svc.Paused
		if op == "continue" {
			signal, dest = svc.Continue, svc.Running
		}
		if _, e = s.Control(signal); e != nil {
			return e
		}
		return wait(dest)
	}
	if op == "stop" || op == "restart" {
		if _, e = s.Control(svc.Stop); e != nil {
			return e
		}
		if e = wait(svc.Stopped); e != nil || op == "stop" {
			return e
		}
	}
	if e = s.Start(); e != nil {
		return e
	}
	return wait(svc.Running)
}
func startupChange(row entry, enabled bool) error {
	rows, e := startupEntries()
	if e != nil {
		return e
	}
	i := slices.IndexFunc(rows, func(r entry) bool { return r.Name == row.Name && r.Source == row.Source })
	if i < 0 || rows[i].target != row.target || !slices.Equal(row.original, rows[i].original) {
		return expired
	}
	if row.Status != "enabled" && row.Status != "disabled" {
		return restricted
	}
	if enabled == (row.Status == "enabled") {
		return nil
	}
	// Keep the Run command and shortcuts intact. Only plain Windows desktop
	// startup approvals have this layout. Do not change policy/packaged entries.
	b := row.original
	if len(b) > 0 && (len(b) != 12 || (b[0] != 2 && b[0] != 3)) {
		return errors.New("managed entry · open startup settings")
	}
	next := make([]byte, 12)
	next[0] = 2
	if !enabled {
		next[0] = 3
		binary.LittleEndian.PutUint64(next[4:], uint64(time.Now().UnixNano()/100+116444736000000000))
	}
	k, e := registry.OpenKey(row.root, approvalBase+row.approval, registry.SET_VALUE|registry.QUERY_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if current, err := row.approvalBytes(); err != nil || !slices.Equal(current, b) {
		return expired
	}
	if e = k.SetBinaryValue(row.Name, next); e != nil {
		return e
	}
	actual, e := row.approvalBytes()
	if e != nil {
		return e
	}
	if !slices.Equal(actual, next) {
		return errors.New("startup update not confirmed")
	}
	return nil
}
func sessionAction(row session, op string) error {
	users, e := sessions()
	if e != nil {
		return e
	}
	if row.ID == 0 || row.Name == "" || !slices.Contains(users, row) {
		return expired
	}
	var fn *windows.LazyProc
	switch op {
	case "disconnect":
		fn = wts.NewProc("WTSDisconnectSession")
	case "signout":
		fn = wts.NewProc("WTSLogoffSession")
	default:
		return errors.New("disconnect|signout")
	}
	if ok, _, err := fn.Call(0, uintptr(row.ID), 0); ok == 0 {
		return err
	}
	return nil
}
