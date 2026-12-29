package daemon

import (
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

// TestTargets measures the time and the memory that docs/design.md allows himem. It needs
// a quiet Mac, so it runs only on request: HIMEM_TARGETS=1 go test -v -run TestTargets ./internal/daemon
func TestTargets(t *testing.T) {
	if os.Getenv("HIMEM_TARGETS") == "" {
		t.Skip("set HIMEM_TARGETS=1")
	}
	bin := t.TempDir() + "/himem"
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.label=dev.himem.lab.none", "-o", bin, "../..")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %v: %s", err, out)
	}
	root, err := filepath.EvalSymlinks(files(t))
	must(t, err)
	l := &lab{t: t, dir: root}
	must(t, os.Link(bin, root+"/bin/himem"))
	for tool, real := range map[string]string{"cargo": "/usr/bin/true", "make": "/bin/sh"} {
		must(t, os.Symlink("himem", root+"/bin/"+tool))
		must(t, os.Symlink(real, root+"/real/"+tool))
	}
	// Unknown commands would not all start together.
	h, hash := loadHistory(""), fnv.New64a()
	hash.Write([]byte(root))
	k := h.identify(int64(hash.Sum64()&caller.ProjectMask), root, append([]string{"make"}, busyLoop...))
	h.learn(k, sched.Run{Peak: 20 * sched.MiB, Cores: 0.5, Clean: true, Duration: time.Minute}, sched.Machine{}, time.Now())
	delete(h.Seen, k.Folder)
	must(t, replace(root+"/history.json", h))
	l.start()
	startDelay(l)
	daemonCost(l)
}

func startDelay(l *lab) {
	const runs = 300
	ways := []struct {
		name  string
		limit time.Duration
		cmd   func() *exec.Cmd
		took  []time.Duration
	}{
		{name: "no himem", cmd: func() *exec.Cmd { c := l.cmd("cargo", "test"); c.Path = l.dir + "/real/cargo"; return c }},
		{name: "let through", limit: 6 * time.Millisecond, cmd: func() *exec.Cmd { return l.cmd("cargo", "--version") }},
		{name: "scheduled", limit: 10 * time.Millisecond, cmd: func() *exec.Cmd { return l.cmd("cargo", "test") }},
	}
	for n := range runs {
		for i := range ways {
			w := &ways[(n+i)%len(ways)]
			c := w.cmd()
			before := time.Now()
			out, err := c.CombinedOutput()
			w.took = append(w.took, time.Since(before))
			if err != nil || len(out) > 0 {
				l.t.Fatalf("%s: %v %s", w.name, err, out)
			}
		}
	}
	for i := range ways {
		slices.Sort(ways[i].took)
	}
	at := func(i int, q float64) time.Duration { return ways[i].took[int(q*(runs-1))] }
	for i, w := range ways {
		added := at(i, 0.5) - at(0, 0.5)
		l.t.Logf("%-12s median %v, 95th percentile %v, slowest %v, added at the median %v", w.name, at(i, 0.5), at(i, 0.95), at(i, 1), added)
		if w.limit > 0 && added > w.limit {
			l.t.Errorf("%s adds %v, more than %v", w.name, added, w.limit)
		}
	}
	if n := len(l.state().Recent); n != 20 {
		l.t.Errorf("the daemon did not see the commands: %d in its list", n)
	}
}

// busyLoop starts a process many times a second, like a build.
var busyLoop = []string{"-c", "while :; do i=0; while [ $i -lt 9000 ]; do i=$((i+1)); done; /bin/sleep .05; done"}

func daemonCost(l *lab) {
	const commands, span = 10, 30 * time.Second
	for range commands {
		l.launch(l.cmd("make", busyLoop...))
	}
	eventually(l.t, "ten running commands", func() bool {
		s := l.state()
		return len(s.Jobs) == commands && !slices.ContainsFunc(s.Jobs, func(j state.Job) bool { return j.Waiting() })
	})
	time.Sleep(3 * time.Second)
	before, err := mac.ReadUsage(l.daemon.Process.Pid)
	must(l.t, err)
	time.Sleep(span)
	after, err := mac.ReadUsage(l.daemon.Process.Pid)
	must(l.t, err)
	demand := 0.0
	for _, j := range l.state().Jobs {
		demand += j.Demand
	}
	share := 100 * float64(after.CPU-before.CPU) / float64(span)
	l.t.Logf("daemon beside %d commands that use %.1f cores: %.3f %% of one core, %.1f MB now, %.1f MB at most",
		commands, demand, share, float64(after.Footprint)/float64(sched.MiB), float64(after.Highest)/float64(sched.MiB))
	if demand < 1 {
		l.t.Errorf("the commands did no work, so this says nothing")
	}
	if share > 0.3 {
		l.t.Errorf("the daemon uses %.3f %% of one core, more than 0.3", share)
	}
	if after.Highest > 20*sched.MiB {
		l.t.Errorf("the daemon used %d MiB, more than 20", after.Highest/sched.MiB)
	}
}
