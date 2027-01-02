package mac

import (
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestUserPIDsWithShortBuffer(t *testing.T) {
	pids, err := listPIDs(procUIDOnly, os.Geteuid(), make([]int32, 1))
	if err != nil || !slices.Contains(pids, int32(os.Getpid())) || len(pids) < 2 {
		t.Fatalf("got %d processes, want the test process and other processes of this user: %v", len(pids), err)
	}
	info, err := ReadProcessInfo(os.Getpid())
	if err != nil || info.Parent != os.Getppid() || info.UID != os.Geteuid() || info.Name == "" {
		t.Fatalf("process info %+v, want parent %d and user %d: %v", info, os.Getppid(), os.Geteuid(), err)
	}
}

func TestAnEndedProcessCanBeReadUntilItsParentCollectsIt(t *testing.T) {
	cmd := exec.Command("/usr/bin/true")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	io.Copy(io.Discard, out)
	time.Sleep(100 * time.Millisecond)
	info, err := ReadProcessInfo(cmd.Process.Pid)
	if err != nil || info.Parent != os.Getpid() {
		t.Errorf("%+v, %v", info, err)
	}
}
