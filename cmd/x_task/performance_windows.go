package main

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"math"
	"slices"
	"strconv"
	"strings"
	"unsafe"
)

var pdh = windows.NewLazySystemDLL("pdh.dll")
var pdhOpen = pdh.NewProc("PdhOpenQueryW")
var pdhAdd = pdh.NewProc("PdhAddEnglishCounterW")
var pdhCollect = pdh.NewProc("PdhCollectQueryData")
var pdhArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
var pdhClose = pdh.NewProc("PdhCloseQuery")

type counters struct{ q, read, write, idle, latency, queue, gpu, memory, frequency, dedicated, shared uintptr }

func processorName() string {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if e != nil {
		return "—"
	}
	defer k.Close()
	name, _, _ := k.GetStringValue("ProcessorNameString")
	return strings.TrimSpace(name)
}

var performanceInfo = kernel.NewProc("K32GetPerformanceInfo")

func memoryBreakdown(m *summary) {
	var x struct {
		Size                                                                              uint32
		Total, Limit, Peak, Physical, Available, Cache, Kernel, Paged, Nonpaged, PageSize uintptr
		Handles, Processes, Threads                                                       uint32
	}
	x.Size = uint32(unsafe.Sizeof(x))
	if ok, _, _ := performanceInfo.Call(uintptr(unsafe.Pointer(&x)), uintptr(x.Size)); ok == 0 {
		return
	}
	m.Cached = uint64(x.Cache * x.PageSize)
	m.KernelPaged = uint64(x.Paged * x.PageSize)
	m.KernelNonpaged = uint64(x.Nonpaged * x.PageSize)
	m.CommitPeak = uint64(x.Peak * x.PageSize)
	m.Commit = uint64(x.Total * x.PageSize)
	m.Limit = uint64(x.Limit * x.PageSize)
}

type disk struct {
	Name              string
	Read, Write, Busy float64
	LatencyMS, Queue  float64
}

func newCounters() *counters {
	c := &counters{}
	if r, _, _ := pdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&c.q))); r != 0 {
		return c
	}
	add := func(path string) uintptr {
		var h uintptr
		r, _, _ := pdhAdd.Call(c.q, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(path))), 0, uintptr(unsafe.Pointer(&h)))
		if r != 0 {
			return 0
		}
		return h
	}
	c.read = add(`\PhysicalDisk(*)\Disk Read Bytes/sec`)
	c.write = add(`\PhysicalDisk(*)\Disk Write Bytes/sec`)
	c.idle = add(`\PhysicalDisk(*)\% Idle Time`)
	c.latency = add(`\PhysicalDisk(*)\Avg. Disk sec/Transfer`)
	c.queue = add(`\PhysicalDisk(*)\Current Disk Queue Length`)
	c.frequency = add(`\Processor Information(*)\Processor Frequency`)
	c.dedicated = add(`\GPU Adapter Memory(*)\Dedicated Usage`)
	c.shared = add(`\GPU Adapter Memory(*)\Shared Usage`)
	c.gpu = add(`\GPU Engine(*)\Utilization Percentage`)
	c.memory = add(`\GPU Process Memory(*)\Dedicated Usage`)
	return c
}
func (c *counters) close() {
	if c.q != 0 {
		pdhClose.Call(c.q)
		c.q = 0
	}
}

type counterItem struct {
	Name   *uint16
	Status uint32
	_      uint32
	Value  float64
}

func values(h uintptr, fn func(string, float64)) {
	if h == 0 {
		return
	}
	var size, count uint32
	for range 3 {
		size = 0
		const format = 0x200 | 0x8000
		pdhArray.Call(h, format, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
		if size == 0 || size > 32<<20 {
			return
		}
		buf := make([]byte, size)
		r, _, _ := pdhArray.Call(h, format, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
		if uint32(r) == 0x800007d2 {
			continue
		}
		if r != 0 || uint64(count)*uint64(unsafe.Sizeof(counterItem{})) > uint64(len(buf)) {
			return
		}
		for _, v := range unsafe.Slice((*counterItem)(unsafe.Pointer(&buf[0])), count) {
			if v.Status <= 1 && v.Name != nil && !math.IsNaN(v.Value) && !math.IsInf(v.Value, 0) {
				fn(windows.UTF16PtrToString(v.Name), max(0, v.Value))
			}
		}
		break
	}
}
func gpuID(key string) (uint32, string) {
	num, tail, ok := strings.Cut(strings.TrimPrefix(key, "pid_"), "_")
	if !ok {
		return 0, ""
	}
	pid, _ := strconv.ParseUint(num, 10, 32)
	return uint32(pid), tail
}
func (c *counters) collect(v *snapshot) {
	if c.q == 0 {
		return
	}
	if r, _, _ := pdhCollect.Call(c.q); r != 0 {
		return
	}
	values(c.frequency, func(name string, x float64) {
		if name == "_Total" {
			v.MHz = x
		}
	})
	values(c.dedicated, func(name string, x float64) {
		if name != "_Total" {
			v.Dedicated += uint64(x)
		}
	})
	values(c.shared, func(name string, x float64) {
		if name != "_Total" {
			v.Shared += uint64(x)
		}
	})
	d := map[string]*disk{}
	get := func(n string) *disk {
		if d[n] == nil {
			d[n] = &disk{Name: n, Busy: -1, LatencyMS: -1, Queue: -1}
		}
		return d[n]
	}
	values(c.read, func(n string, x float64) { get(n).Read = x })
	values(c.write, func(n string, x float64) { get(n).Write = x })
	values(c.idle, func(n string, x float64) { get(n).Busy = max(0, 100-x) })
	values(c.latency, func(n string, x float64) { get(n).LatencyMS = x * 1000 })
	values(c.queue, func(n string, x float64) { get(n).Queue = x })
	for name, item := range d {
		if name == "_Total" {
			continue
		}
		v.Disks = append(v.Disks, *item)
		v.DiskRead += item.Read
		v.DiskWrite += item.Write
		v.DiskBusy = max(v.DiskBusy, item.Busy)
	}
	slices.SortFunc(v.Disks, func(a, b disk) int { return strings.Compare(a.Name, b.Name) })
	byPID := map[uint32]*proc{}
	for i := range v.Procs {
		byPID[v.Procs[i].PID] = &v.Procs[i]
	}
	engines := map[string]float64{}
	values(c.gpu, func(n string, x float64) {
		pid, eng := gpuID(n)
		if eng == "" {
			return
		}
		engines[eng] += x
		if p := byPID[pid]; p != nil {
			p.GPU = min(100, max(p.GPU, x))
		}
	})
	for _, busy := range engines {
		v.GPU = min(100, max(v.GPU, busy))
	}
	v.Engines = splitEngines(engines)
	values(c.memory, func(n string, x float64) {
		pid, _ := gpuID(n)
		if p := byPID[pid]; p != nil {
			p.VRAM += uint64(x)
		}
	})
}
