// Package mac reads macOS: the machine, its processes, and the calls x/sys lacks.
package mac

import (
	"fmt"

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
