package mac_test

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

func start(t testing.TB, cmd *exec.Cmd) (io.WriteCloser, *bufio.Reader) {
	t.Helper()
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		if cmd.ProcessState == nil {
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
		}
	})
	return in, bufio.NewReader(out)
}

func scan(t testing.TB, out io.Reader, args ...any) {
	t.Helper()
	if _, err := fmt.Fscanln(out, args...); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryChild(t *testing.T) {
	if os.Getenv("HIMEM_TEST_CHILD") != "memory" {
		return
	}
	var u unix.Rusage
	report := func() {
		if err := unix.Getrusage(unix.RUSAGE_SELF, &u); err != nil {
			t.Fatal(err)
		}
		fmt.Println(u.Utime.Nano() + u.Stime.Nano())
		os.Stdin.Read(make([]byte, 1))
	}
	report()
	buf := make([]byte, 32<<20)
	for i := 0; i < len(buf); i += os.Getpagesize() {
		buf[i] = 1
	}
	for deadline := time.Now().Add(50 * time.Millisecond); time.Now().Before(deadline); {
	}
	report()
	runtime.KeepAlive(buf)
}

func TestReadProcess(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMemoryChild$", "--", "a b", "", "tail")
	cmd.Env = []string{"HIMEM_TEST_CHILD=memory", "WANTED=a=b", "EMPTY=", "GORACE=atexit_sleep_ms=0"}
	cmd.Dir = t.TempDir()
	in, out := start(t, cmd)
	var cpu1, cpu2 time.Duration
	scan(t, out, &cpu1)
	pid := cmd.Process.Pid
	p, err := mac.ReadProcess(pid, "WANTED", "EMPTY", "MISSING")
	if err != nil {
		t.Fatal(err)
	}
	if p.PID != pid || p.Start == 0 || !slices.Equal(p.Argv, cmd.Args) || !maps.Equal(p.Env, map[string]string{"WANTED": "a=b", "EMPTY": ""}) {
		t.Fatalf("process = %+v, want pid %d and args %q with requested environment only", p, pid, cmd.Args)
	}
	dir, err := filepath.EvalSymlinks(cmd.Dir)
	if err != nil || p.Dir != dir {
		t.Fatalf("cwd %q, want %q (%v)", p.Dir, dir, err)
	}
	ps, err := exec.Command("/bin/ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil || strings.TrimSpace(string(ps)) != strconv.Itoa(p.Parent) || p.Parent != os.Getpid() {
		t.Fatalf("parent %d, ps %s (%v)", p.Parent, ps, err)
	}
	fmt.Fprint(in, "x")
	scan(t, out, &cpu2)
	after, err := mac.ReadUsage(pid)
	if err != nil {
		t.Fatal(err)
	}
	growth := after.Footprint - p.Footprint
	cpu := after.CPU - p.CPU
	t.Logf("growth %d, CPU %v vs getrusage %v, runnable %v", growth, cpu, cpu2-cpu1, after.Runnable-p.Runnable)
	// Race instrumentation also touches shadow memory for each page.
	if after.ID != p.ID || growth < 30*sched.MiB || growth > 80*sched.MiB {
		t.Errorf("before %+v, after %+v", p.Usage, after)
	}
	if cpu <= 0 || cpu < (cpu2-cpu1)*8/10 || cpu > (cpu2-cpu1)*12/10 || after.Runnable <= p.Runnable || after.PageIns < p.PageIns {
		t.Errorf("before %+v, after %+v, getrusage delta %v", p.Usage, after, cpu2-cpu1)
	}
}

func TestEmptyArgvZero(t *testing.T) {
	cmd := exec.Command("/bin/cat", "-u")
	cmd.Args[0] = ""
	cmd.Env = []string{"UNREQUESTED=private"}
	in, out := start(t, cmd)
	fmt.Fprintln(in, "ready")
	var ready string
	scan(t, out, &ready)
	p, err := mac.ReadProcess(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Argv, cmd.Args) || len(p.Env) != 0 {
		t.Fatalf("got argv %q env %q, want argv %q and no environment", p.Argv, p.Env, cmd.Args)
	}
}
