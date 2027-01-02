package mac_test

import (
	"fmt"
	"math"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
)

func TestBooted(t *testing.T) {
	at, err := mac.Booted()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "kern.boottime").Output()
	if want := fmt.Sprintf("sec = %d,", at.Unix()); err != nil || !strings.Contains(string(out), want) {
		t.Errorf("no %q in %q, %v", want, out, err)
	}
}

func TestCapacityMatchesSysctl(t *testing.T) {
	cpus, ram, err := mac.Capacity()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.ncpu", "hw.memsize").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(strings.Fields(string(out)), " ")
	if have := fmt.Sprintf("%d %d", cpus, ram); have != want {
		t.Errorf("capacity = %s, want %s", have, want)
	}
}

func TestMachine(t *testing.T) {
	read := func() mac.Reading {
		r, err := mac.ReadMachine()
		if err != nil {
			t.Fatal(err)
		}
		if r.FreeAtNormal < r.Free || r.Pressure == mac.PressureNormal && r.FreeAtNormal != r.Free {
			t.Errorf("free %d, %d at normal pressure, at pressure %d", r.Free, r.FreeAtNormal, r.Pressure)
		}
		return r
	}
	before := read()
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "hw.pagesize", "vm.compressor.swapper.swapouts_total", "kern.memorystatus_vm_pressure_level").Output()
	if err != nil {
		t.Fatal(err)
	}
	var page, swaps int64
	var pressure uint32
	if _, err := fmt.Fscan(strings.NewReader(string(out)), &page, &swaps, &pressure); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command("/usr/bin/notifyutil", "-g", "com.apple.system.thermalpressurelevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	var key string
	var thermal uint64
	if _, err := fmt.Sscan(string(out), &key, &thermal); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	after := read()
	_, ram, err := mac.Capacity()
	if err != nil {
		t.Fatal(err)
	}
	if after.Free < 0 || after.Free > ram || int64(after.Free)%page != 0 {
		t.Errorf("invalid free memory %d", after.Free)
	}
	if int64(before.SwapOut) > swaps*page || int64(after.SwapOut) < swaps*page {
		t.Errorf("sysctl swapout bytes %d outside [%d, %d]", swaps*page, before.SwapOut, after.SwapOut)
	}
	if before.Pressure != pressure && after.Pressure != pressure {
		t.Errorf("pressure %d, sysctl %d", after.Pressure, pressure)
	}
	if !before.ThermalKnown || !after.ThermalKnown || (before.Thermal != thermal && after.Thermal != thermal) {
		t.Errorf("thermal %d (known %t), notifyutil %d", after.Thermal, after.ThermalKnown, thermal)
	}
	busy := after.BusySince(before)
	if !(busy > 0 && busy <= 1) {
		t.Errorf("CPU busy share %g", busy)
	}
	out, err = exec.Command("/usr/bin/vm_stat").Output()
	if err != nil {
		t.Fatal(err)
	}
	pages := func(name string) (n float64) {
		_, rest, _ := strings.Cut(string(out), "Pages "+name+":")
		if _, err := fmt.Sscan(rest, &n); err != nil {
			t.Fatal(name, err)
		}
		return n
	}
	held := pages("occupied by compressor")
	share := 100 * held / (held + pages("free") + pages("speculative") + pages("active") + pages("inactive"))
	if off := float64(after.CompressorShare) - share; after.CompressorShare == 0 || math.Abs(off) > 3 {
		t.Errorf("compressor share %d%%, vm_stat %.1f%%", after.CompressorShare, share)
	}
	t.Logf("compressor share %d%%, vm_stat %.1f%%", after.CompressorShare, share)
	t.Logf("free %d, swapped out %d, pressure %d, thermal %d, busy %.3f", after.Free, after.SwapOut, after.Pressure, after.Thermal, busy)
}
