package mac_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
)

func TestLockChild(t *testing.T) {
	spec := os.Getenv("HIMEM_TEST_LOCK")
	if spec == "" {
		return
	}
	lk := unix.Flock_t{Type: unix.F_RDLCK}
	if _, err := fmt.Sscan(spec, &lk.Start, &lk.Len); err != nil {
		t.Fatal(err)
	}
	if err := unix.FcntlFlock(3, unix.F_SETLK, &lk); err != nil {
		t.Fatal(err)
	}
	fmt.Println(os.Getpid())
	os.Stdin.Read(make([]byte, 1))
}

func TestHolders(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "queue")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := os.Open(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	want := map[int]unix.Flock_t{}
	for _, i := range rand.Perm(40) {
		lk := unix.Flock_t{Start: int64(i) << 55, Len: int64(i%3 + 1)}
		if i == 39 {
			lk.Len = 0
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestLockChild$")
		cmd.ExtraFiles = []*os.File{reader}
		cmd.Env = []string{fmt.Sprintf("HIMEM_TEST_LOCK=%d %d", lk.Start, lk.Len), "GORACE=atexit_sleep_ms=0"}
		_, out := start(t, cmd)
		var ready int
		scan(t, out, &ready)
		want[cmd.Process.Pid] = lk
	}
	got, err := mac.Holders(int(file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	for _, lk := range got {
		expected, ok := want[int(lk.Pid)]
		if !ok || lk.Start != expected.Start || lk.Len != expected.Len {
			t.Fatalf("unexpected holder %+v, want %+v", lk, expected)
		}
		delete(want, int(lk.Pid))
	}
	if len(want) != 0 {
		t.Fatalf("missed %d locks: %v", len(want), want)
	}
	if _, err := mac.Holders(-1); !errors.Is(err, unix.EBADF) {
		t.Errorf("want EBADF, got %v", err)
	}
}
