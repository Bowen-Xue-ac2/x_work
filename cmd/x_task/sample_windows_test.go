package main

import (
	"golang.org/x/sys/windows"
	"os"
	"testing"
	"time"
)

func TestSampler(t *testing.T) {
	s := sampler{perf: newCounters()}
	defer s.close()
	a, e := s.sample(true)
	if e != nil {
		t.Fatal(e)
	}
	time.Sleep(600 * time.Millisecond)
	b, e := s.sample(false)
	if e != nil {
		t.Fatal(e)
	}
	self, ok := findProcess(b, uint32(os.Getpid()))
	if !ok || self.Working == 0 || self.Born == 0 || len(a.Procs) == 0 || b.Total == 0 || len(b.Cores) == 0 || b.CPU < 0 || b.CPU > 100 {
		t.Fatal("missing native telemetry")
	}
	apps := 0
	for _, p := range b.Procs {
		if p.Window {
			apps++
		}
	}
	ids := make([]uint32, 8192)
	var size uint32
	if err := windows.EnumProcesses(ids, &size); err == nil && int(size/4) > len(b.Procs)+20 {
		t.Fatal("incomplete process inventory")
	}
	if _, err := inspect(self); err != nil {
		t.Fatal(err)
	}
	t.Logf("processes %d · apps %d · services %d · startup %d · sessions %d · sockets %d · cores %d · cpu %.2f · gpu %.2f · disks %d · adapters %d · collection %v · warnings %v", len(b.Procs), apps, len(b.Services), len(b.Startup), len(b.Users), len(b.Ports), len(b.Cores), b.CPU, b.GPU, len(b.Disks), len(b.Adapters), time.Since(b.At), b.Warnings)
}
func TestHardwareAndEngines(t *testing.T) {
	records := []byte{0, 0, 0, 0, 8, 0, 0, 0, 3, 0, 0, 0, 8, 0, 0, 0, 0, 0, 0, 0, 8, 0, 0, 0}
	if a, b := countTopology(records); a != 2 || b != 1 {
		t.Fatal("topology")
	}
	if a, b := countTopology(records[:13]); a != 0 || b != 0 {
		t.Fatal("truncation")
	}
	g := splitEngines(map[string]float64{"luid_B_phys_0_eng_1_engtype_3D": 67, "luid_A_phys_0_eng_2_engtype_Copy": 114, "luid_A_phys_0_eng_1_engtype_VideoDecode": 2, "invalid": 1})
	if len(g) != 3 || g[0].Adapter != 0 || g[0].Index != 1 || g[1].Busy != 100 || g[2].Adapter != 1 || g[2].Kind != "3D" {
		t.Fatal(g)
	}
	if mbps(0) != "—" || mbps(2500000000) != "2500.0" {
		t.Fatal("link speed units")
	}
}

func TestInventoryUsesOnlySelectedTable(t *testing.T) {
	for _, page := range []int{startup, servicesPage, portsPage} {
		var s sampler
		v, err := s.samplePage(true, page)
		if err != nil || len(v.Procs) == 0 || s.perf != nil || len(v.Users) != 0 || len(v.Adapters) != 0 ||
			(page != startup && len(v.Startup) != 0) || (page != servicesPage && len(v.Services) != 0) ||
			(page != portsPage && len(v.Ports) != 0) {
			t.Fatalf("wrong table for %d: %v", page, err)
		}
	}
}

func TestRates(t *testing.T) {
	s := sampler{}
	sample := func(id, ticks int64) snapshot {
		v := snapshot{summary: summary{Cores: []float64{0, 0}, At: time.Now()}, Procs: []proc{{ident: ident{123, id}, Name: "sample", Ticks: ticks, Read: ticks}}}
		s.rates(&v, 1)
		return v
	}
	sample(1, 100)
	v := sample(1, 10000100)
	if v.Procs[0].CPU != 50 || v.History[0].Ticks != 10000000 {
		t.Fatal("delta")
	}
	if sample(2, 90000000).Procs[0].CPU != 0 {
		t.Fatal("recycled PID inherited resource use")
	}
}
