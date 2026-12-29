package mac

import (
	"errors"

	"golang.org/x/sys/unix"
)

// Watch adds a process to the event loop's kqueue. ESRCH means it exited
// before registration and no exit status will arrive.
func Watch(kq, pid int) error {
	change := unix.Kevent_t{
		Ident: uint64(pid), Filter: unix.EVFILT_PROC,
		Flags:  unix.EV_ADD | unix.EV_RECEIPT | unix.EV_CLEAR,
		Fflags: unix.NOTE_EXEC | unix.NOTE_EXIT | unix.NOTE_EXITSTATUS,
	}
	var receipt [1]unix.Kevent_t
	n, err := unix.Kevent(kq, []unix.Kevent_t{change}, receipt[:], &unix.Timespec{})
	if err != nil {
		return err
	}
	// EV_ERROR is set even on a successful receipt. Data is the errno.
	if n != 1 || receipt[0].Flags&unix.EV_ERROR == 0 {
		return errors.New("kevent: missing process registration receipt")
	}
	if receipt[0].Data != 0 {
		return unix.Errno(receipt[0].Data)
	}
	return nil
}

type Event struct {
	PID         int
	Exec, Exit  bool
	Status      unix.WaitStatus
	StatusKnown bool
}

// ProcessEvent accepts only process notifications. Exec and exit may
// arrive together if a command finishes before the loop wakes.
func ProcessEvent(k unix.Kevent_t) (Event, bool) {
	if k.Filter != unix.EVFILT_PROC || k.Flags&unix.EV_ERROR != 0 {
		return Event{}, false
	}
	return Event{
		PID: int(k.Ident), Exec: k.Fflags&unix.NOTE_EXEC != 0, Exit: k.Fflags&unix.NOTE_EXIT != 0,
		Status: unix.WaitStatus(k.Data), StatusKnown: k.Fflags&unix.NOTE_EXITSTATUS != 0,
	}, true
}
