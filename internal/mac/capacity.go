// Package mac reads the state of a macOS machine and its processes.
package mac

import (
	"fmt"

	"golang.org/x/sys/unix"
)

type Bytes uint64

const (
	MiB Bytes = 1 << 20
	GiB Bytes = 1 << 30
)

// Capacity is what the hardware has, before anything runs on it.
type Capacity struct {
	CPUs   int
	Memory Bytes
}

func ReadCapacity() (Capacity, error) {
	cpus, err := unix.SysctlUint32("hw.ncpu")
	if err != nil {
		return Capacity{}, fmt.Errorf("read hw.ncpu: %w", err)
	}
	memory, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return Capacity{}, fmt.Errorf("read hw.memsize: %w", err)
	}
	return Capacity{CPUs: int(cpus), Memory: Bytes(memory)}, nil
}
