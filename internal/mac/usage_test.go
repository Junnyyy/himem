package mac_test

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

func TestUsageKeepsPeakAndDisk(t *testing.T) {
	read := func() mac.Usage {
		u, err := mac.ReadUsage(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	const size = 64 << 20
	before := read()
	pages, err := unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < size; i += os.Getpagesize() {
		pages[i] = 1
	}
	if err := unix.Munmap(pages); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(make([]byte, 8<<20)); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	after := read()
	if after.Highest < before.Footprint+size*9/10 || after.Footprint > after.Highest-size/2 {
		t.Errorf("a %d byte mapping came and went: before %+v, after %+v", size, before, after)
	}
	if grown := after.Disk - before.Disk; grown < 8*sched.MiB {
		t.Errorf("wrote 8 MiB, disk use grew by %d", grown)
	}
}
