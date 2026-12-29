package mac_test

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"

	"github.com/Junnyyy/himem/internal/mac"
)

func identity(t testing.TB, pid int) mac.ID {
	t.Helper()
	u, err := mac.ReadUsage(pid)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// The shell and its child each wait on a separate pipe. Closing the
// shell's pipe leaves the child running under launchd.
func family(t *testing.T) (*exec.Cmd, io.WriteCloser, int, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	cmd := exec.Command("/bin/sh", "-c", `/bin/sh -c 'read line; exit 7' <&3 & echo $!; read line; exit 0`)
	cmd.ExtraFiles = []*os.File{r}
	in, out := start(t, cmd)
	r.Close()
	var pid int
	scan(t, out, &pid)
	return cmd, in, pid, w
}

func TestTrees(t *testing.T) {
	cmd, in, pid, _ := family(t)
	root := identity(t, os.Getpid())
	child := identity(t, cmd.Process.Pid)
	grandchild := identity(t, pid)
	var trees mac.Trees
	check := func(roots []mac.ID, want map[mac.ID]mac.ID) {
		t.Helper()
		got, err := trees.Snapshot(roots)
		if err != nil {
			t.Fatal(err)
		}
		for owner, group := range got {
			for _, u := range group {
				if u.Footprint <= 0 || want[u.ID] != owner {
					t.Fatalf("unexpected member %+v under %+v, want %v", u, owner, want)
				}
				delete(want, u.ID)
			}
		}
		if len(want) != 0 {
			t.Fatalf("missing members %v in %v", want, got)
		}
	}
	stale := root
	stale.Start--
	check([]mac.ID{stale}, map[mac.ID]mac.ID{})
	check([]mac.ID{root, child}, map[mac.ID]mac.ID{root: root, child: child, grandchild: child})
	check([]mac.ID{root}, map[mac.ID]mac.ID{root: root, child: root, grandchild: root})
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	p, err := mac.ReadProcess(pid)
	if err != nil || p.Parent != 1 {
		t.Fatalf("parent after exit = %d, err %v", p.Parent, err)
	}
	check([]mac.ID{root}, map[mac.ID]mac.ID{root: root, grandchild: root})
	check([]mac.ID{root, grandchild}, map[mac.ID]mac.ID{root: root, grandchild: grandchild})
	check([]mac.ID{stale}, map[mac.ID]mac.ID{})
}

func BenchmarkSnapshot(b *testing.B) {
	for _, n := range []int{1, 100} {
		b.Run(fmt.Sprintf("%d-processes", n), func(b *testing.B) {
			for i := 1; i < n; i++ {
				cmd := exec.Command("/bin/sh", "-c", "echo ready; read line; exit 0")
				_, out := start(b, cmd)
				var ready string
				scan(b, out, &ready)
			}
			roots := []mac.ID{identity(b, os.Getpid())}
			var trees mac.Trees
			b.ReportAllocs()
			for b.Loop() {
				got, err := trees.Snapshot(roots)
				if err != nil || len(got[roots[0]]) != n {
					b.Fatalf("got %d, want %d: %v", len(got[roots[0]]), n, err)
				}
			}
		})
	}
}
