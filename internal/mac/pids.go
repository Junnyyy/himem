package mac

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	procUIDOnly  = 4
	procPPIDOnly = 6
	launchd      = 1
)

func listPIDs(filter, value int, buf []int32) ([]int32, error) {
	const size = unsafe.Sizeof(int32(0))
	if cap(buf) == 0 {
		n, _, _ := call(procListPIDs, uintptr(filter), uintptr(value), 0, 0, 0, 0)
		if n == 0 {
			return nil, fmt.Errorf("proc_listpids: no process count")
		}
		buf = make([]int32, n/size)
	}
	for {
		buf = buf[:cap(buf)]
		n, _, _ := call(procListPIDs, uintptr(filter), uintptr(value), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))*size, 0, 0)
		if neverEmpty := filter == procUIDOnly || value == launchd; n == 0 && neverEmpty { // 0 is also how it reports a failure
			return nil, fmt.Errorf("proc_listpids: cannot list processes")
		}
		if count := int(n / size); count < len(buf) {
			return buf[:count], nil
		}
		buf = make([]int32, len(buf)*2)
	}
}

type ProcessInfo struct {
	Parent int
	Name   string
	UID    int
}

func ReadProcessInfo(pid int) (ProcessInfo, error) {
	// sys/proc_info.h, proc_bsdshortinfo.
	const procPIDTShortBSDInfo, orZombie = 13, 1
	var info struct {
		pid, parent uint32
		_           [2]uint32
		name        [16]byte
		_           uint32
		uid         uint32
		_           [6]uint32
	}
	n, _, _ := call(procPIDInfo, uintptr(pid), procPIDTShortBSDInfo, orZombie, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), 0)
	if n != unsafe.Sizeof(info) || int(info.pid) != pid {
		return ProcessInfo{}, fmt.Errorf("proc_pidinfo: no process information for pid %d", pid)
	}
	return ProcessInfo{int(info.parent), unix.ByteSliceToString(info.name[:]), int(info.uid)}, nil
}
