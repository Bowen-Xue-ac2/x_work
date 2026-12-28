// x_task is the local Windows resource monitor for X_WORK.
package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var memoryStatus = kernel.NewProc("GlobalMemoryStatusEx")
var user32 = windows.NewLazySystemDLL("user32.dll")
var hungWindow = user32.NewProc("IsHungAppWindow")
var windowOwner = user32.NewProc("GetWindow")
var dwmAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")

type ident struct {
	PID  uint32
	Born int64
}
type proc struct {
	ident
	Parent, Session, Threads, Handles, Faults uint32
	Name                                      string
	Priority                                  int32
	CPU                                       float64
	Working, Private, Peak, Commit, Virtual   uint64
	Ticks, Read, Write                        int64
	ReadRate, WriteRate                       float64
	Window, Hung                              bool
	GPU                                       float64
	VRAM                                      uint64
	hwnd                                      uintptr
}
type link struct {
	Name                      string
	RX, TX                    uint64
	ReceiveBits, TransmitBits uint64
	Errors, Drops             uint64
	Down, Up                  float64
	Physical                  bool
}
type summary struct {
	Hardware
	Engines                                                            []gpuEngine
	CPUModel                                                           string
	MHz                                                                float64
	Cached, KernelPaged, KernelNonpaged, CommitPeak, Dedicated, Shared uint64
	KernelPct                                                          float64
	At                                                                 time.Time
	CPU                                                                float64
	Cores                                                              []float64
	Total, Available, Commit, Limit                                    uint64
	Threads, Handles                                                   uint64
	Down, Up, DiskRead, DiskWrite, DiskBusy, GPU                       float64
	Adapters                                                           []link
	Disks                                                              []disk
	Uptime                                                             uint64
}
type snapshot struct {
	summary
	Procs    []proc
	Services []service
	Startup  []entry
	Users    []session
	Ports    []socket
	History  []history
	Warnings []string
}
type processor struct {
	Idle, Kernel, User, DPC, Interrupt int64
	Count                              uint32
	_                                  uint32
}
type memInfo struct {
	Size, Load                                                            uint32
	Total, Available, PageTotal, PageFree, Virtual, VirtualFree, Extended uint64
}
type sampler struct {
	cpuModel   string
	previous   map[ident]proc
	cpu        []processor
	links      map[uint64]link
	last       time.Time
	perf       *counters
	history    map[string]history
	buf        []byte
	lastSlow   time.Time
	services   []service
	ports      []socket
	startup    []entry
	users      []session
	slowErrors []string
}
type history struct {
	Name               string
	Ticks, Read, Write int64
	Peak               uint64
	Last               time.Time
	Active             int
}

func (s *sampler) processes() ([]proc, error) {
	if len(s.buf) == 0 {
		s.buf = make([]byte, 1<<20)
	}
	for {
		var need uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&s.buf[0]), uint32(len(s.buf)), &need)
		if err == windows.STATUS_INFO_LENGTH_MISMATCH && need < 128<<20 && len(s.buf) < 128<<20 {
			s.buf = make([]byte, max(int(need)+65536, len(s.buf)*2))
			continue
		}
		if err != nil {
			return nil, err
		}
		break
	}
	rows := make([]proc, 0, len(s.previous)+64)
	for i := 0; ; {
		if i < 0 || i+int(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{})) > len(s.buf) {
			return nil, errors.New("incomplete process record")
		}
		v := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&s.buf[i]))
		if v.UniqueProcessID != 0 {
			name := v.ImageName.String()
			if name == "" {
				name = fmt.Sprintf("PID %d", v.UniqueProcessID)
			}
			rows = append(rows, proc{ident: ident{uint32(v.UniqueProcessID), v.CreateTime}, Parent: uint32(v.InheritedFromUniqueProcessID), Session: v.SessionID, Name: name, Threads: v.NumberOfThreads, Handles: v.HandleCount, Priority: v.BasePriority, Faults: v.PageFaultCount, Working: uint64(v.WorkingSetSize), Private: uint64(max(0, v.WorkingSetPrivateSize)), Peak: uint64(v.PeakWorkingSetSize), Commit: uint64(v.PrivatePageCount), Virtual: uint64(v.VirtualSize), Ticks: v.UserTime + v.KernelTime, Read: v.ReadTransferCount, Write: v.WriteTransferCount, GPU: -1})
		}
		if v.NextEntryOffset == 0 {
			break
		}
		i += int(v.NextEntryOffset)
	}
	runtime.KeepAlive(s.buf)
	return rows, nil
}
func (s *sampler) system(m *summary) error {
	var x memInfo
	x.Size = uint32(unsafe.Sizeof(x))
	ok, _, e := memoryStatus.Call(uintptr(unsafe.Pointer(&x)))
	if ok == 0 {
		return e
	}
	m.Total = x.Total
	m.Available = x.Available
	m.Commit = x.PageTotal - x.PageFree
	m.Limit = x.PageTotal
	ms, _, _ := kernel.NewProc("GetTickCount64").Call()
	m.Uptime = uint64(ms) / 1000
	next := make([]processor, max(1, windows.GetActiveProcessorCount(0xffff)))
	var used uint32
	size := uint32(unsafe.Sizeof(next[0]))
	if err := windows.NtQuerySystemInformation(windows.SystemProcessorPerformanceInformation, unsafe.Pointer(&next[0]), uint32(len(next))*size, &used); err != nil {
		return err
	}
	next = next[:min(len(next), int(used/size))]
	var busy, total, kernelBusy int64
	for i, c := range next {
		pct := -1.0
		if i < len(s.cpu) {
			prev := s.cpu[i]
			span := c.Kernel + c.User - prev.Kernel - prev.User
			work := span - (c.Idle - prev.Idle)
			if span > 0 {
				work = max(int64(0), min(span, work))
				total += span
				busy += work
				kernelBusy += max(0, c.Kernel-prev.Kernel-c.Idle+prev.Idle)
				pct = 100 * float64(work) / float64(span)
			}
		}
		m.Cores = append(m.Cores, pct)
	}
	if total > 0 {
		m.CPU = 100 * float64(busy) / float64(total)
		m.KernelPct = 100 * float64(kernelBusy) / float64(total)
	}
	s.cpu = next
	if s.cpuModel == "" {
		s.cpuModel = processorName()
	}
	m.CPUModel = s.cpuModel
	m.Hardware = systemHardware()
	memoryBreakdown(m)
	return nil
}
func (s *sampler) network(m *summary, dt float64) error {
	var table *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfTableNormal, &table); err != nil {
		return err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	next := map[uint64]link{}
	for _, r := range unsafe.Slice(&table.Table[0], table.NumEntries) {
		if r.OperStatus != 1 || r.Type == 24 {
			continue
		}
		v := link{Name: windows.UTF16ToString(r.Alias[:]), RX: r.InOctets, TX: r.OutOctets, Physical: r.InterfaceAndOperStatusFlags&1 != 0}
		v.ReceiveBits, v.TransmitBits = r.ReceiveLinkSpeed, r.TransmitLinkSpeed
		v.Errors, v.Drops = r.InErrors+r.OutErrors, r.InDiscards+r.OutDiscards
		if old, ok := s.links[r.InterfaceLuid]; ok && dt > 0 {
			if v.RX >= old.RX {
				v.Down = float64(v.RX-old.RX) / dt
			}
			if v.TX >= old.TX {
				v.Up = float64(v.TX-old.TX) / dt
			}
		}
		next[r.InterfaceLuid] = v
		if v.Physical {
			m.Down += v.Down
			m.Up += v.Up
		}
		m.Adapters = append(m.Adapters, v)
	}
	s.links = next
	return nil
}

// Keep history in RAM only. First samples are baselines, not usage since boot.
func (s *sampler) rates(v *snapshot, dt float64) {
	if s.history == nil {
		s.history = map[string]history{}
	}
	for k, x := range s.history {
		x.Active = 0
		s.history[k] = x
	}
	next := make(map[ident]proc, len(v.Procs))
	for i := range v.Procs {
		p := &v.Procs[i]
		v.Threads += uint64(p.Threads)
		v.Handles += uint64(p.Handles)
		h := s.history[p.Name]
		h.Name = p.Name
		h.Active++
		h.Last = v.At
		h.Peak = max(h.Peak, p.Working)
		if old, ok := s.previous[p.ident]; ok && dt > 0 {
			ticks := max(0, p.Ticks-old.Ticks)
			r := max(0, p.Read-old.Read)
			w := max(0, p.Write-old.Write)
			p.CPU = math.Min(100, float64(ticks)/(1e5*dt*float64(max(1, len(v.Cores)))))
			p.ReadRate = float64(r) / dt
			p.WriteRate = float64(w) / dt
			h.Ticks += ticks
			h.Read += r
			h.Write += w
		}
		next[p.ident] = *p
		s.history[p.Name] = h
	}
	for name, h := range s.history {
		if h.Active == 0 && v.At.Sub(h.Last) > 24*time.Hour {
			delete(s.history, name)
			continue
		}
		v.History = append(v.History, h)
	}
	s.previous = next
}
func (s *sampler) sample(force bool) (snapshot, error) {
	return s.samplePage(force, -1)
}

// A one-shot inventory does not need PDH rates, unrelated system tables,
// top-level windows or a second sample. The live UI still gets every page.
func (s *sampler) samplePage(force bool, only int) (snapshot, error) {
	var v snapshot
	v.At = time.Now()
	v.CPU = -1
	v.KernelPct = -1
	v.GPU = -1
	v.DiskBusy = -1
	dt := v.At.Sub(s.last).Seconds()
	var err error
	v.Procs, err = s.processes()
	if err != nil {
		return v, err
	}
	warn := func(name string, e error) {
		if e != nil {
			v.Warnings = append(v.Warnings, name+": "+e.Error())
		}
	}
	if _, ok := findProcess(v, 4); !ok {
		v.Warnings = append(v.Warnings, "Partial process list · restricted Windows session")
	}
	warn("system", s.system(&v.summary))
	switch only {
	case portsPage:
		v.Ports, err = ports()
		warn("ports", err)
		return v, nil
	case servicesPage:
		v.Services, err = services()
		warn("services", err)
		return v, nil
	case startup:
		v.Startup, err = startupEntries()
		warn("startup", err)
		return v, nil
	}
	warn("network", s.network(&v.summary, dt))
	s.rates(&v, dt)
	s.last = v.At
	if s.perf != nil {
		s.perf.collect(&v)
	}
	// Bind cached rows to the process that owned them when sampled. A reused
	// PID must not redirect a command while the user is typing.
	owners := make(map[uint32]int64, len(v.Procs))
	for _, p := range v.Procs {
		owners[p.PID] = p.Born
	}
	if force || v.At.Sub(s.lastSlow) >= 3*time.Second {
		s.lastSlow = v.At
		s.slowErrors = nil
		fail := func(n string, e error) {
			if e != nil {
				s.slowErrors = append(s.slowErrors, n+": "+e.Error())
			}
		}
		s.services, err = services()
		for i := range s.services {
			s.services[i].ownerBorn = owners[s.services[i].PID]
		}
		fail("services", err)
		s.startup, err = startupEntries()
		fail("startup", err)
		s.users, err = sessions()
		fail("users", err)
	}
	v.Services = s.services
	v.Users = s.users
	v.Startup = s.startup
	v.Warnings = append(v.Warnings, s.slowErrors...)
	v.Ports, err = ports()
	for i := range v.Ports {
		v.Ports[i].ownerBorn = owners[v.Ports[i].PID]
	}
	warn("ports", err)
	windowsFor(v.Procs)
	return v, nil
}
func (s *sampler) close() {
	if s.perf != nil {
		s.perf.close()
	}
}
func processName(v snapshot, pid uint32) string {
	for _, p := range v.Procs {
		if p.PID == pid {
			return p.Name
		}
	}
	return "—"
}
func findProcess(v snapshot, pid uint32) (proc, bool) {
	i := slices.IndexFunc(v.Procs, func(p proc) bool { return p.PID == pid })
	if i < 0 {
		return proc{}, false
	}
	return v.Procs[i], true
}
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r >= 127 && r <= 159 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return ' '
		}
		return r
	}, s)
}
func self(pid uint32) bool { return pid == uint32(os.Getpid()) }
