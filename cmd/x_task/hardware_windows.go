package main

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

type Hardware struct {
	Sockets, PhysicalCores int
	InstalledRAM           uint64
}

// Read the documented, variable-size SYSTEM_LOGICAL_PROCESSOR_INFORMATION_EX
// headers. Do not assume a fixed processor mask or a single processor group.
func countTopology(data []byte) (cores, sockets int) {
	for len(data) > 0 {
		if len(data) < 8 {
			return 0, 0
		}
		n := binary.LittleEndian.Uint32(data[4:])
		if n < 8 || uint64(n) > uint64(len(data)) {
			return 0, 0
		}
		switch binary.LittleEndian.Uint32(data) {
		case 0:
			cores++ // RelationProcessorCore
		case 3:
			sockets++ // RelationProcessorPackage
		}
		data = data[n:]
	}
	return
}

var systemHardware = sync.OnceValue(func() Hardware {
	var h Hardware
	memory := kernel.NewProc("GetPhysicallyInstalledSystemMemory")
	var kb uint64
	if memory.Find() == nil {
		if ok, _, _ := memory.Call(uintptr(unsafe.Pointer(&kb))); ok != 0 {
			h.InstalledRAM = kb * 1024
		}
	}
	query := kernel.NewProc("GetLogicalProcessorInformationEx")
	if query.Find() != nil {
		return h
	}
	const all = 0xffff
	var n uint32
	query.Call(all, 0, uintptr(unsafe.Pointer(&n)))
	if n < 8 || n > 4<<20 {
		return h
	}
	p := make([]byte, n)
	ok, _, _ := query.Call(all, uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&n)))
	if ok != 0 && n <= uint32(len(p)) {
		h.PhysicalCores, h.Sockets = countTopology(p[:n])
	}
	return h
})

type gpuEngine struct {
	Adapter, Index int
	Kind           string
	Busy           float64
}

// One engine may be used by several processes. Group by the full adapter
// key (LUID + physical index), then label the local adapters consistently.
func splitEngines(load map[string]float64) []gpuEngine {
	ids := map[string]int{}
	var keys []string
	for k := range load {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out []gpuEngine
	for _, k := range keys {
		adapter, rest, ok := strings.Cut(k, "_eng_")
		if !ok || adapter == "" {
			continue
		}
		num, kind, ok := strings.Cut(rest, "_engtype_")
		i, err := strconv.Atoi(num)
		if !ok || err != nil || i < 0 || kind == "" {
			continue
		}
		if _, ok := ids[adapter]; !ok {
			ids[adapter] = len(ids)
		}
		out = append(out, gpuEngine{ids[adapter], i, clean(kind), min(100, max(0, load[k]))})
	}
	slices.SortStableFunc(out, func(a, b gpuEngine) int {
		if a.Adapter != b.Adapter {
			return a.Adapter - b.Adapter
		}
		return a.Index - b.Index
	})
	return out
}
func mbps(n uint64) string {
	if n == 0 || n == ^uint64(0) {
		return "—"
	}
	return fmt.Sprintf("%.1f", float64(n)/1e6)
}
