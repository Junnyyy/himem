package mac

import (
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/Junnyyy/himem/internal/sched"
)

type ID struct {
	PID   int
	Start uint64 // ri_proc_start_abstime, stable across exec
}

type Usage struct {
	ID
	Parent        int // not from ReadUsage
	Footprint     sched.Bytes
	Highest       sched.Bytes // of this process so far, between samples too
	CPU, Runnable time.Duration
	Children      time.Duration // processor time of the children that it has waited for
	PageIns       uint64
	Disk          sched.Bytes // read and written
}

// sys/resource.h, rusage_info_v4.
type rusageV4 struct {
	_                [16]byte
	user, system     uint64
	_                [2]uint64
	pageIns          uint64
	_                [2]uint64
	footprint, start uint64
	_                uint64
	children         [2]uint64 // user, system
	_                [4]uint64
	read, written    uint64
	_                [10]uint64
	highest          uint64
	_                [5]uint64
	runnable         uint64
}

func ReadUsage(pid int) (Usage, error) {
	scale, err := timebase()
	if err != nil {
		return Usage{}, err
	}
	var r rusageV4
	_, _, errno := call(procPIDRusage, uintptr(pid), 4, uintptr(unsafe.Pointer(&r)), 0, 0, 0)
	if errno != 0 {
		return Usage{}, errno
	}
	return Usage{
		ID:        ID{pid, r.start},
		Footprint: sched.Bytes(r.footprint),
		Highest:   sched.Bytes(r.highest),
		CPU:       scale.duration(r.user + r.system),
		Runnable:  scale.duration(r.runnable),
		Children:  scale.duration(r.children[0] + r.children[1]),
		PageIns:   r.pageIns,
		Disk:      sched.Bytes(r.read + r.written),
	}, nil
}

type machScale struct{ numer, denom uint32 }

var timebase = sync.OnceValues(func() (machScale, error) {
	var scale machScale
	status, _, _ := call(machTimebaseInfo, uintptr(unsafe.Pointer(&scale)), 0, 0, 0, 0, 0)
	if status != 0 {
		return scale, fmt.Errorf("mach_timebase_info: %d", status)
	}
	return scale, nil
})

func (s machScale) duration(ticks uint64) time.Duration {
	n, d := uint64(s.numer), uint64(s.denom)
	return time.Duration(ticks/d*n + ticks%d*n/d)
}
