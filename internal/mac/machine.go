// Package mac reads macOS: the machine, its processes, and the calls x/sys lacks.
package mac

import (
	"fmt"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/sched"
)

// Capacity returns the processor count and memory of this Mac.
func Capacity() (cpus int, ram sched.Bytes, err error) {
	n, err := unix.SysctlUint32("hw.ncpu")
	if err != nil {
		return 0, 0, fmt.Errorf("read hw.ncpu: %w", err)
	}
	memory, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0, 0, fmt.Errorf("read hw.memsize: %w", err)
	}
	return int(n), sched.Bytes(memory), nil
}

type Reading struct {
	Free, SwapOut sched.Bytes
	Pressure      uint32
	Thermal       uint64
	ThermalKnown  bool
	ticks         [4]uint32 // PROCESSOR_CPU_LOAD_INFO: user, system, idle, nice
}

// BusySince returns the fraction of all CPU time spent busy, or zero
// if the host counters have not advanced.
func (r Reading) BusySince(prev Reading) float64 {
	var total uint64
	for i, ticks := range r.ticks {
		total += uint64(ticks - prev.ticks[i])
	}
	if total == 0 {
		return 0
	}
	idle := uint64(r.ticks[2] - prev.ticks[2])
	return float64(total-idle) / float64(total)
}

func freePages(free, external, speculative uint32) sched.Bytes {
	// The counters can change between reads.
	return sched.Bytes(free-min(free, speculative)) + sched.Bytes(external-min(external, speculative))/2
}

func ReadMachine() (Reading, error) {
	var r Reading
	free, err := unix.SysctlUint32("vm.page_free_count")
	if err != nil {
		return r, err
	}
	external, err := unix.SysctlUint32("vm.page_pageable_external_count")
	if err != nil {
		return r, err
	}
	speculative, err := unix.SysctlUint32("vm.page_speculative_count")
	if err != nil {
		return r, err
	}
	swap, err := unix.SysctlUint64("vm.compressor.swapper.swapouts_total")
	if err != nil {
		return r, err
	}
	r.Pressure, err = unix.SysctlUint32("kern.memorystatus_vm_pressure_level")
	if err != nil {
		return r, err
	}
	page := sched.Bytes(os.Getpagesize())
	r.Free = page * freePages(free, external, speculative)
	r.SwapOut = page * sched.Bytes(swap)
	if err := r.readCPU(); err != nil {
		return r, err
	}
	r.Thermal, r.ThermalKnown = thermal()
	return r, nil
}

// host_statistics caches the aggregate across short samples. Fetch the
// live per-processor counters and release the array returned by Mach.
func (r *Reading) readCPU() error {
	const processorCPULoadInfo = 2
	host, task := ports()
	var cpus, words uint32
	var data *[4]uint32
	status, _, _ := call(hostProcessorInfo, host, processorCPULoadInfo,
		uintptr(unsafe.Pointer(&cpus)), uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&words)), 0)
	if status != 0 {
		return fmt.Errorf("host_processor_info: %d", status)
	}
	for _, cpu := range unsafe.Slice(data, cpus) {
		for i, ticks := range cpu {
			r.ticks[i] += ticks
		}
	}
	status, _, _ = call(machVMDeallocate, task, uintptr(unsafe.Pointer(data)), uintptr(words)*4, 0, 0, 0)
	if status != 0 {
		return fmt.Errorf("mach_vm_deallocate: %d", status)
	}
	return nil
}

var ports = sync.OnceValues(func() (uintptr, uintptr) {
	host, _, _ := call(machHostSelf, 0, 0, 0, 0, 0, 0)
	task, _, _ := call(machTaskSelf, 0, 0, 0, 0, 0, 0)
	return host, task
})

var thermalToken = sync.OnceValues(func() (int32, bool) {
	name := []byte("com.apple.system.thermalpressurelevel\x00")
	var token int32
	status, _, _ := call(notifyRegisterCheck, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&token)), 0, 0, 0, 0)
	return token, status == 0
})

func thermal() (uint64, bool) {
	token, ok := thermalToken()
	if !ok {
		return 0, false
	}
	var state uint64
	status, _, _ := call(notifyGetState, uintptr(token), uintptr(unsafe.Pointer(&state)), 0, 0, 0, 0)
	return state, status == 0
}
