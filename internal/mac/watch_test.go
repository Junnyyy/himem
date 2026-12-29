package mac_test

import (
	"errors"
	"fmt"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
)

func queue(t *testing.T) int {
	t.Helper()
	q, err := unix.Kqueue()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(q) })
	return q
}

func event(t *testing.T, q, pid int) mac.Event {
	t.Helper()
	var buf [1]unix.Kevent_t
	timeout := unix.NsecToTimespec(int64(2 * time.Second))
	n, err := unix.Kevent(q, nil, buf[:], &timeout)
	if err != nil || n != 1 {
		t.Fatalf("kevent: %d events, err %v", n, err)
	}
	e, ok := mac.ProcessEvent(buf[0])
	if !ok || e.PID != pid {
		t.Fatalf("unexpected event %+v", buf[0])
	}
	return e
}

func TestWatchNonChild(t *testing.T) {
	_, _, pid, w := family(t)
	q := queue(t)
	if err := mac.Watch(q, pid); err != nil {
		t.Fatal(err)
	}
	w.Close()
	e := event(t, q, pid)
	if !e.Exit || !e.StatusKnown || !e.Status.Exited() || e.Status.ExitStatus() != 7 {
		t.Fatalf("want exit 7, got %+v", e)
	}
}

func TestWatchExecThenExit(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `echo ready; read line; exec /bin/cat`)
	in, out := start(t, cmd)
	var ready string
	scan(t, out, &ready)
	pid := cmd.Process.Pid
	q := queue(t)
	if err := mac.Watch(q, pid); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(in, "exec")
	if e := event(t, q, pid); !e.Exec || e.Exit || e.StatusKnown {
		t.Fatalf("want exec, got %+v", e)
	}
	in.Close()
	if e := event(t, q, pid); !e.Exit || !e.StatusKnown || e.Status.ExitStatus() != 0 {
		t.Fatalf("want exit 0, got %+v", e)
	}
}

func TestWatchDead(t *testing.T) {
	cmd := exec.Command("/usr/bin/true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if err := mac.Watch(queue(t), cmd.Process.Pid); !errors.Is(err, unix.ESRCH) {
		t.Fatalf("want ESRCH for reaped pid, got %v", err)
	}
}
