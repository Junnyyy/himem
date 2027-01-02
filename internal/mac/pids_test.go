package mac

import (
	"os"
	"slices"
	"testing"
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
