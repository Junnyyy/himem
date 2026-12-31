package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const script = `#!/bin/sh
echo "$1" >> ran
case "$1" in
  block|hold|next) read line; exit 0 ;;
  side) echo "effect"; read line; exit 0 ;;
  lines) printf '1\n2\n3\n4\n5\n'; exit 7 ;;
  json) echo '{"ok":true}' ;;
  fail) exit 23 ;;
  nested) for i in 1 2 3 4; do cargo test & done; wait ;;
  orphan) cargo test child <&3 & while ! test -f child; do sleep .01; done ;;
  test) if test "$2" = child; then echo $$ > child; read line; echo done > finished; fi ;;
  send) exec dd if=/dev/zero bs=65536 count=16 2>/dev/null ;;
  receive) exec wc -c ;;
  leave) sleep 60 </dev/null >/dev/null 2>&1 & sleep 1; echo $! > left ;;
  image) docker build .; read line ;;
  behind) docker build . & while ! test -s docker; do sleep .01; done ;;
  become) exec docker build . ;;
  check) read line; echo "$$:$line:$MARK:$PWD" >&3 ;;
esac
exit 0
`

// The test binary can stand in for a tool that is not a program of macOS.
func TestMain(m *testing.M) {
	if name := os.Getenv("HIMEM_TEST_PRINT"); name != "" {
		fmt.Print(os.Getenv(name))
		return
	}
	os.Exit(m.Run())
}

type lab struct {
	t      *testing.T
	dir    string
	daemon *exec.Cmd
}

func TestCommands(t *testing.T) {
	t.Parallel()
	bin := t.TempDir() + "/himem"
	build := exec.Command("go", "build", "-ldflags", fmt.Sprintf("-X main.label=dev.himem.lab.%d", os.Getpid()), "-o", bin, "../..")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %v: %s", err, out)
	}
	for name, check := range map[string]func(*lab){
		"restart": restart, "order": order, "signals": signals, "crash": crash, "nested": nested, "orphan": orphan,
		"pipe": pipeline, "head": head, "burst": burst, "exec": execution, "stderr": stderr, "bypass": bypass, "unchanged": unchanged, "limits": limits, "late": lateReader, "stop and grant": stopAndGrant, "stop and crash": stopAndCrash,
		"cancel": cancel, "retry": retried, "leftover": leftover, "delegate": delegated, "log": logged, "server": served,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, err := filepath.EvalSymlinks(files(t))
			must(t, err)
			l := &lab{t: t, dir: root}
			must(t, os.Link(bin, root+"/bin/himem"))
			for _, tool := range []string{"make", "cargo", "npx"} {
				must(t, os.Symlink("himem", root+"/bin/"+tool))
				must(t, os.WriteFile(root+"/real/"+tool, []byte(script), 0700))
			}
			// An estimate larger than any test Mac forces a queue without
			// allocating memory or replacing the machine readings.
			h := loadHistory("")
			hash := fnv.New64a()
			hash.Write([]byte(root))
			for _, arg := range []string{"block", "hold", "orphan", "nested", "send", "receive"} {
				k := h.identify(int64(hash.Sum64()&caller.ProjectMask), root, []string{"make", arg})
				h.learn(k, sched.Run{Peak: 1 << 44, Clean: true, Duration: time.Minute}, sched.Machine{}, time.Now())
				delete(h.Seen, k.Folder)
			}
			must(t, replace(root+"/history.json", h))
			must(t, os.WriteFile(root+"/state.json", []byte("{bad"), 0600))
			l.start()
			check(l)
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (l *lab) cmd(tool string, args ...string) *exec.Cmd {
	ctx, cancel := context.WithTimeout(l.t.Context(), 5*time.Minute)
	l.t.Cleanup(cancel)
	c := exec.CommandContext(ctx, l.dir+"/bin/"+tool, args...)
	// macOS can lose a SIGKILL that arrives during exec. After this delay, Go sends another one.
	c.WaitDelay = 10 * time.Second
	c.Dir = l.dir
	c.Env = []string{"HOME=" + l.dir + "/wrong", "PATH=" + l.dir + "/bin:" + l.dir + "/real:/bin:/usr/bin", "CODEX_THREAD_ID=private", "MARK=kept"}
	return c
}

func (l *lab) launch(c *exec.Cmd) {
	l.t.Helper()
	must(l.t, c.Start())
	l.t.Cleanup(func() {
		if c.ProcessState == nil {
			c.Process.Kill()
			c.Wait()
		}
	})
}

func (l *lab) start() {
	before := l.state().Updated
	l.daemon = l.cmd("himem", "daemon")
	l.daemon.Stderr = os.Stderr
	l.launch(l.daemon)
	eventually(l.t, "daemon startup", func() bool { return l.state().Updated.After(before) })
}

func (l *lab) read(name string) string {
	data, _ := os.ReadFile(l.dir + "/" + name)
	return string(data)
}
func (l *lab) state() state.State { var st state.State; readJSON(l.dir+"/state.json", &st); return st }
func (l *lab) output(c *exec.Cmd, name string) {
	f, err := os.Create(l.dir + "/" + name)
	must(l.t, err)
	l.t.Cleanup(func() { f.Close() })
	c.Stdout, c.Stderr = f, f
}

func (l *lab) waitFor(name, text string) {
	l.t.Helper()
	eventually(l.t, text+" in "+name, func() bool { return strings.Contains(l.read(name), text) })
}

func (l *lab) queued(pid int) state.Job {
	l.t.Helper()
	var found state.Job
	eventually(l.t, fmt.Sprintf("queued pid %d", pid), func() bool {
		for _, j := range l.state().Jobs {
			if j.PID == pid && j.Waiting() {
				found = j
				return true
			}
		}
		return false
	})
	return found
}

func (l *lab) block() (*exec.Cmd, func()) {
	c := l.cmd("make", "block")
	in, err := c.StdinPipe()
	must(l.t, err)
	l.launch(c)
	l.waitFor("ran", "block")
	eventually(l.t, "large reservation", func() bool { return l.state().ForAgents < 0 })
	return c, func() { in.Close(); must(l.t, c.Wait()) }
}

func served(l *lab) {
	if testing.Short() {
		l.t.Skip("a server teaches himem only after it has not grown for a minute")
	}
	serve := func() (*exec.Cmd, state.Job) {
		c := l.cmd("npx", "next", "start")
		_, err := c.StdinPipe()
		must(l.t, err)
		l.launch(c)
		var job state.Job
		eventually(l.t, "a running server", func() bool {
			jobs := l.state().Jobs
			if len(jobs) != 1 || jobs[0].PID != c.Process.Pid || jobs[0].Waiting() {
				return false
			}
			job = jobs[0]
			return true
		})
		return c, job
	}
	var before state.Job
	var row state.Run
	// A busy Mac can delay a sample, and himem learns nothing from such a run.
	for try := 1; try == 1 || row.Incomplete && try <= 3; try++ {
		var c *exec.Cmd
		c, before = serve()
		// The daemon measures the minute with another clock.
		settled := func(j state.Job) bool { return j.Settled(time.Now().Add(-time.Second)) }
		for jobs := l.state().Jobs; len(jobs) == 1 && !settled(jobs[0]); jobs = l.state().Jobs {
			time.Sleep(50 * time.Millisecond)
		}
		must(l.t, c.Process.Signal(unix.SIGTERM))
		c.Wait()
		eventually(l.t, "a line in the log", func() bool { return strings.Count(l.read("runs.jsonl"), "\n") == try })
		lines := strings.Split(strings.TrimSpace(l.read("runs.jsonl")), "\n")
		row = state.Run{}
		must(l.t, json.Unmarshal([]byte(lines[len(lines)-1]), &row))
	}
	if !row.Served || row.Incomplete || row.Exit != 143 || row.Free == 0 || row.LowestFree == 0 || row.LowestFree > row.Free {
		l.t.Fatalf("%+v", row)
	}
	if _, after := serve(); before.Estimate.Memory < sched.GiB || after.Estimate.Memory > 64*sched.MiB {
		l.t.Fatal("expected", before.Estimate.Memory, "and after someone stopped it", after.Estimate.Memory)
	}
}

func order(l *lab) {
	_, release := l.block()
	a := l.cmd("make", "hold")
	in, err := a.StdinPipe()
	must(l.t, err)
	l.launch(a)
	l.queued(a.Process.Pid)
	b := l.cmd("make", "fail", "--token", "SECRET")
	l.output(b, "capture")
	l.launch(b)
	j := l.queued(b.Process.Pid)
	if j.Decision.Position != 2 || j.Command != "make fail" || j.Agent != "Codex" {
		l.t.Fatal(j)
	}
	l.waitFor("capture", "safe to run again")
	release()
	l.waitFor("ran", "hold")
	l.queued(b.Process.Pid)
	in.Close()
	must(l.t, a.Wait())
	if err := b.Wait(); err == nil || b.ProcessState.ExitCode() != 23 {
		l.t.Fatal(err)
	}
	if l.read("ran") != "block\nhold\nfail\n" || !strings.Contains(l.read("capture"), "himem: starting") {
		l.t.Fatal(l.read("ran"), l.read("capture"))
	}
	eventually(l.t, "exit status", func() bool { r := l.state().Recent; return len(r) == 3 && r[0].Exit == 23 })
	l.waitFor("runs.jsonl", `"Exit":23`)
	for _, name := range []string{"state.json", "history.json", "runs.jsonl", "capture"} {
		if strings.Contains(l.read(name), "SECRET") {
			l.t.Fatal(name)
		}
	}
}

func signals(l *lab) {
	running, _ := l.block()
	w := l.cmd("make", "victim")
	l.output(w, "stop")
	l.launch(w)
	old := l.queued(w.Process.Pid)
	must(l.t, w.Process.Signal(unix.SIGTERM))
	if err := w.Wait(); err == nil || w.ProcessState.ExitCode() != 143 || !strings.Contains(l.read("stop"), "never started") {
		l.t.Fatal(err, l.read("stop"))
	}
	eventually(l.t, "cancelled job", func() bool { r := l.state().Recent; return len(r) > 0 && r[0].Started.IsZero() })
	retry := l.cmd("make", "victim")
	l.launch(retry)
	if j := l.queued(retry.Process.Pid); !j.Place.Equal(old.Place) || !j.Submitted.After(old.Submitted) {
		l.t.Fatal("lost place", j)
	}
	must(l.t, running.Process.Signal(unix.SIGTERM))
	if running.Wait() == nil || running.ProcessState.Sys().(syscall.WaitStatus).Signal() != unix.SIGTERM {
		l.t.Fatal(running.ProcessState)
	}
	must(l.t, retry.Wait())
	if l.read("ran") != "block\nvictim\n" {
		l.t.Fatal(l.read("ran"))
	}
}

func crash(l *lab) {
	_, release := l.block()
	w := l.cmd("make", "side")
	in, err := w.StdinPipe()
	must(l.t, err)
	l.output(w, "log")
	l.launch(w)
	l.waitFor("log", "safe to run again")
	must(l.t, l.daemon.Process.Kill())
	l.daemon.Wait()
	l.waitFor("log", "effect")
	log := l.read("log")
	if start := strings.Index(log, "himem: starting"); start < 0 || start > strings.Index(log, "effect") || !strings.Contains(log, "without scheduling") {
		l.t.Fatal(log)
	}
	release()
	l.start()
	next := l.cmd("make", "after")
	l.output(next, "after")
	l.launch(next)
	l.waitFor("ran", "after")
	must(l.t, next.Wait())
	if strings.Contains(l.read("after"), "without scheduling") || strings.Count(l.read("ran"), "side") != 1 {
		l.t.Fatal(l.read("after"), l.read("ran"))
	}
	in.Close()
	must(l.t, w.Wait())
	defer func() {
		if l.t.Failed() {
			l.t.Logf("jobs %+v, recent %+v", l.state().Jobs, l.state().Recent)
		}
	}()
	// Two exits that the daemon sees at once have no order.
	eventually(l.t, "unscheduled exit", func() bool {
		return slices.ContainsFunc(l.state().Recent, func(p state.Past) bool { return p.PID == w.Process.Pid && p.Unscheduled })
	})
}

func restart(l *lab) {
	_, release := l.block()
	w := l.cmd("make", "after")
	l.output(w, "log")
	l.launch(w)
	old := l.queued(w.Process.Pid)
	tag := l.state().Turns.Jobs[w.Process.Pid]
	if !tag.Tagged || tag.Session == "" || tag.Tag == 0 {
		l.t.Fatal("waiting job has no tag", tag)
	}
	// Keep the caller from ringing until its replacement daemon is ready.
	must(l.t, w.Process.Signal(unix.SIGSTOP))
	must(l.t, l.daemon.Process.Kill())
	l.daemon.Wait()
	l.start()
	if j := l.queued(w.Process.Pid); !j.Submitted.Equal(old.Submitted) {
		l.t.Fatal("lost original arrival")
	}
	if got := l.state().Turns.Jobs[w.Process.Pid]; got.Tag != tag.Tag || got.Session != tag.Session || !got.Tagged {
		l.t.Fatal("tag changed", tag, got)
	}
	must(l.t, w.Process.Signal(unix.SIGCONT))
	l.waitFor("log", "safe to run again")
	release()
	must(l.t, w.Wait())
	if log := l.read("log"); !strings.Contains(log, "himem: starting") || strings.Contains(log, "without scheduling") {
		l.t.Fatal(log)
	}
}

func nested(l *lab) {
	c := l.cmd("make", "nested")
	l.output(c, "nested")
	must(l.t, c.Run())
	if strings.Count(l.read("ran"), "test") != 4 || strings.Contains(l.read("nested"), "without scheduling") {
		l.t.Fatal(l.read("ran"), l.read("nested"))
	}
	eventually(l.t, "one finished job", func() bool { return len(l.state().Recent) == 1 })
}

func orphan(l *lab) {
	defer func() {
		if l.t.Failed() {
			l.t.Log(l.read("ran"), l.read("child"), l.read("finished"), l.read("state.json"))
		}
	}()
	r, w, err := os.Pipe()
	must(l.t, err)
	defer r.Close()
	defer w.Close()
	c := l.cmd("make", "orphan")
	c.ExtraFiles = []*os.File{r}
	must(l.t, c.Run())
	next := l.cmd("make", "after")
	l.launch(next)
	l.queued(next.Process.Pid)
	w.Close()
	l.waitFor("finished", "done")
	must(l.t, next.Wait())
	if l.read("ran") != "orphan\ntest\nafter\n" {
		l.t.Fatal(l.read("ran"))
	}
}

func pipeline(l *lab) {
	// The first writer fills a real pipe and cannot exit until the queued
	// reader runs. No fixture releases it: the progress window must do so.
	c, d := l.cmd("make", "send"), l.cmd("make", "receive")
	r, w, err := os.Pipe()
	must(l.t, err)
	defer r.Close()
	defer w.Close()
	c.Stdout, d.Stdin = w, r
	l.launch(c)
	l.waitFor("ran", "send")
	w.Close()
	l.output(d, "pipe")
	l.launch(d)
	l.queued(d.Process.Pid)
	must(l.t, d.Wait())
	must(l.t, c.Wait())
	if out := l.read("pipe"); !strings.HasSuffix(strings.TrimSpace(out), "1048576") || !strings.Contains(out, "himem: starting") || strings.Contains(out, "without scheduling") {
		l.t.Fatal(out)
	}
}

func head(l *lab) {
	_, release := l.block()
	c := l.cmd("make")
	c.Path = "/bin/bash"
	c.Args = []string{"bash", "-c", "set -o pipefail; make lines 2>&1 | head -5"}
	l.output(c, "head")
	l.launch(c)
	q := l.cmd("make", "marker")
	l.output(q, "marker")
	l.launch(q)
	eventually(l.t, "queued piped output", func() bool {
		for _, j := range l.state().Jobs {
			if j.Command == "make lines" && j.Waiting() {
				return true
			}
		}
		return false
	})
	l.waitFor("marker", "NOT STARTED")
	release()
	if c.Wait() == nil || c.ProcessState.ExitCode() != 7 || l.read("head") != "1\n2\n3\n4\n5\n" {
		l.t.Fatal(c.ProcessState, l.read("head"))
	}
	must(l.t, q.Wait())
}

func burst(l *lab) {
	_, release := l.block()
	var commands []*exec.Cmd
	for i := range 80 {
		c := l.cmd("make", "burst"+strconv.Itoa(i))
		l.output(c, strconv.Itoa(i))
		l.launch(c)
		commands = append(commands, c)
	}
	eventually(l.t, "80 queued callers", func() bool { return len(l.state().Jobs) == 81 })
	release()
	for i, c := range commands {
		must(l.t, c.Wait())
		s := l.read(strconv.Itoa(i))
		if strings.Contains(s, "without scheduling") || strings.Count(s, "himem:") > 4 || strings.Contains(s, "NOT STARTED") && !strings.Contains(s, "himem: starting") {
			l.t.Fatal(i, s)
		}
	}
	if strings.Count(l.read("ran"), "burst") != 80 {
		l.t.Fatal(l.read("ran"))
	}
	eventually(l.t, "20 recent", func() bool { s := l.state(); return len(s.Jobs) == 0 && len(s.Recent) == 20 })
}

func execution(l *lab) {
	c := l.cmd("make", "check")
	c.Stdin = strings.NewReader("hello\n")
	f, err := os.Create(l.dir + "/extra")
	must(l.t, err)
	defer f.Close()
	c.ExtraFiles = []*os.File{f}
	must(l.t, c.Run())
	if got, want := l.read("extra"), fmt.Sprintf("%d:hello:kept:%s\n", c.Process.Pid, l.dir); got != want {
		l.t.Fatalf("%q want %q", got, want)
	}
}

func (l *lab) fill(w *os.File) {
	fd := int(w.Fd())
	must(l.t, unix.SetNonblock(fd, true))
	for {
		if _, err := unix.Write(fd, make([]byte, 4096)); err == unix.EAGAIN {
			break
		} else if err != nil {
			l.t.Fatal(err)
		}
	}
	must(l.t, unix.SetNonblock(fd, false))
}

func stderr(l *lab) {
	for _, full := range []bool{true, false} {
		r, w, err := os.Pipe()
		must(l.t, err)
		defer w.Close()
		if full {
			defer r.Close()
			l.fill(w)
		} else {
			r.Close()
		}
		c := l.cmd("make", "fail")
		c.Stderr = w
		// Force a notice without waiting for the queue.
		if full {
			must(l.t, os.Rename(l.dir+"/queue", l.dir+"/away"))
		}
		if c.Run() == nil || c.ProcessState.ExitCode() != 23 {
			l.t.Fatal(c.ProcessState)
		}
	}
}

func bypass(l *lab) {
	must(l.t, os.Rename(l.dir+"/queue", l.dir+"/away"))
	for _, arg := range []string{"metadata", "--version", "test"} {
		c := l.cmd("cargo", arg)
		if arg == "test" {
			c.Env = append(c.Env, "HIMEM=off")
		}
		l.output(c, "bypass")
		if err := c.Run(); err != nil || l.read("bypass") != "" {
			l.t.Fatal(err, l.read("bypass"))
		}
	}
	c := l.cmd("make", "json")
	if out, err := c.CombinedOutput(); err != nil || string(out) != "{\"ok\":true}\n" {
		l.t.Fatal(err, string(out))
	}
}

// unchanged runs commands with and without himem in PATH, and compares what they write and how
// they end. The comparison stands for "the same as without himem" in the design.
func unchanged(l *lab) {
	tool := func(name, text string) { must(l.t, os.WriteFile(l.dir+"/real/"+name, []byte(text), 0700)) }
	tool("gradle", "echo \"plain $*\"\n")
	tool("pytest", "#!/no/such/python\n")
	tool("mvn", "#!/bin/sh\necho \"mvn $*\"\n")
	for _, name := range []string{"gradle", "pytest", "mvn", "npm"} {
		must(l.t, os.Symlink("himem", l.dir+"/bin/"+name))
	}
	// Another himem on PATH, with shims of its own.
	other := l.dir + "/other"
	must(l.t, os.Mkdir(other, 0700))
	data, err := os.ReadFile(l.dir + "/bin/himem")
	must(l.t, err)
	must(l.t, os.WriteFile(other+"/himem", data, 0700))
	must(l.t, os.Symlink("himem", other+"/mvn"))

	without := l.dir + "/real:" + other + ":/bin:/usr/bin"
	must(l.t, os.WriteFile(l.dir+"/path", []byte(without), 0600))
	run := func(path, line string) string {
		ctx, cancel := context.WithTimeout(l.t.Context(), 10*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, "/bin/bash", "-c", line)
		c.Dir = l.dir
		c.Env = []string{"PATH=" + path, "CODEX_THREAD_ID=private"}
		c.WaitDelay = time.Second
		out, _ := c.CombinedOutput()
		return fmt.Sprintf("%s(exit %d)", out, c.ProcessState.ExitCode())
	}
	for _, line := range []string{
		"mvn --version", "mvn verify", "Mvn verify", // case, and two himems
		"gradle tasks", "gradle build", "HIMEM=off gradle build", // no #! line
		`PATH=$PATH:/x; tool=$(command -v mvn); env -i "$tool" verify; env -i PATH=/bin "$tool" verify`,
	} {
		want := run(without, line)
		if got := run(l.dir+"/bin:"+strings.Replace(without, l.dir+"/real:"+other, other+":"+l.dir+"/real", 1), line); got != want || !strings.Contains(want, "(exit 0)") {
			l.t.Errorf("%s\nwithout himem %s\nwith himem %s", line, want, got)
		}
	}
	with := l.dir + "/bin:" + without
	for line, want := range map[string][]string{
		"pytest a":               {"pytest: /no/such/python: bad interpreter: no such file or directory", "(exit 126)"},
		"npm test":               {"command not found: npm", "(exit 127)"},
		"exec -a mk mvn package": {"mvn package\n(exit 0)"},
	} {
		got := run(with, line)
		for _, part := range want {
			if !strings.Contains(got, part) {
				l.t.Errorf("%s: %q lacks %q", line, got, part)
			}
		}
	}
	eventually(l.t, "the queue knows a command by its file, not by argv[0]", func() bool {
		return slices.ContainsFunc(l.state().Recent, func(p state.Past) bool { return p.Command == "mvn package" })
	})
	// macOS clears DYLD variables when it starts a program of its own, so the tool is a copy.
	self, err := os.Executable()
	must(l.t, err)
	must(l.t, os.Remove(l.dir+"/real/mvn"))
	must(l.t, os.Symlink(self, l.dir+"/real/mvn"))
	// A link in PATH before `..` leads to another folder than the text of the path does.
	must(l.t, os.Mkdir(l.dir+"/real/sub", 0700))
	must(l.t, os.Symlink("real/sub", l.dir+"/link"))
	must(l.t, os.WriteFile(l.dir+"/mvn", []byte("#!/bin/sh\necho wrong tool\n"), 0700))
	c := l.cmd("mvn", "verify")
	c.Env = append(c.Env, "PATH="+l.dir+"/bin:"+l.dir+"/link/..:/usr/bin:/bin", "DYLD_LIBRARY_PATH=/opt/a b", "HIMEM_TEST_PRINT=DYLD_LIBRARY_PATH")
	out, err := c.Output()
	if err != nil || string(out) != "/opt/a b" {
		l.t.Errorf("DYLD_LIBRARY_PATH %q, %v", out, err)
	}
}

// limits sends signals to queued commands.
func limits(l *lab) {
	_, release := l.block()
	alarm := l.cmd("make", "alarm")
	alarm.Path = "/usr/bin/perl"
	alarm.Args = append([]string{"perl", "-e", "alarm 2; exec @ARGV", l.dir + "/bin/make"}, "alarm")
	l.output(alarm, "alarm")
	l.launch(alarm)
	hup := l.cmd("make", "nohup")
	hup.Path = "/usr/bin/nohup"
	hup.Args = []string{"nohup", l.dir + "/bin/make", "nohup"}
	l.output(hup, "nohup")
	l.launch(hup)
	l.queued(hup.Process.Pid)
	must(l.t, hup.Process.Signal(unix.SIGHUP))
	if alarm.Wait() == nil || alarm.ProcessState.ExitCode() != 128+int(unix.SIGALRM) || !strings.Contains(l.read("alarm"), "never started") {
		l.t.Error("a time limit did not end the wait", alarm.ProcessState, l.read("alarm"))
	}
	release()
	must(l.t, hup.Wait())
	if l.read("ran") != "block\nnohup\n" {
		l.t.Error(l.read("ran"))
	}
}

func lateReader(l *lab) {
	_, release := l.block()
	must(l.t, os.Remove(l.dir+"/real/npx"))
	for _, last := range []struct {
		tool, says string
		exit       int
	}{{"make", "never started", 143}, {"npx", "command not found", 127}} {
		r, w, err := os.Pipe()
		must(l.t, err)
		l.fill(w)
		c := l.cmd(last.tool, "late")
		c.Stderr = w
		l.launch(c)
		must(l.t, w.Close())
		if last.tool == "make" {
			l.queued(c.Process.Pid)
			must(l.t, c.Process.Signal(unix.SIGTERM))
		}
		time.Sleep(200 * time.Millisecond)
		text, err := io.ReadAll(r)
		must(l.t, err)
		r.Close()
		c.Wait()
		if got := strings.TrimLeft(string(text), "\x00"); c.ProcessState.ExitCode() != last.exit || !strings.Contains(got, last.says) {
			l.t.Errorf("%s: %v, stderr %q lacks %q", last.tool, c.ProcessState, got, last.says)
		}
	}
	release()
}

func stopAndGrant(l *lab) {
	_, release := l.block()
	pid := l.stopSlowly(release)
	eventually(l.t, "the stopped command", func() bool {
		for _, p := range l.state().Recent {
			if p.PID == pid {
				if !p.Started.IsZero() {
					l.t.Error("never ran, but is listed as started", p)
				}
				return true
			}
		}
		return false
	})
}

func stopAndCrash(l *lab) {
	_, release := l.block()
	l.stopSlowly(func() {
		must(l.t, l.daemon.Process.Kill())
		l.daemon.Wait()
	})
	release()
}

// stopSlowly stops a queued command while its stderr is full, and calls meanwhile before it reads.
func (l *lab) stopSlowly(meanwhile func()) int {
	r, w, err := os.Pipe()
	must(l.t, err)
	defer r.Close()
	l.fill(w)
	c := l.cmd("make", "victim")
	c.Stderr = w
	l.launch(c)
	must(l.t, w.Close())
	l.queued(c.Process.Pid)
	must(l.t, c.Process.Signal(unix.SIGTERM))
	time.Sleep(50 * time.Millisecond)
	meanwhile()
	time.Sleep(150 * time.Millisecond)
	text, err := io.ReadAll(r)
	must(l.t, err)
	c.Wait()
	got := strings.TrimLeft(string(text), "\x00")
	if c.ProcessState.ExitCode() != 143 || strings.Count(got, "\n") != 1 || !strings.Contains(got, "never started") {
		l.t.Errorf("%v, stderr %q", c.ProcessState, got)
	}
	return c.Process.Pid
}

// cancel stops several waiting commands at once, as an agent does. A dying process loses its lock
// before its exit event, and must not count as one that ran.
func cancel(l *lab) {
	_, release := l.block()
	const n = 40
	for round := range 3 {
		var commands []*exec.Cmd
		for i := range n {
			c := l.cmd("make", fmt.Sprintf("victim%d.%d", round, i))
			l.launch(c)
			commands = append(commands, c)
		}
		eventually(l.t, "victims", func() bool { return len(l.state().Jobs) == n+1 })
		for _, c := range commands {
			c.Process.Signal(unix.SIGTERM)
		}
		for _, c := range commands {
			c.Wait()
		}
		eventually(l.t, "an empty queue", func() bool { return len(l.state().Jobs) == 1 })
		for _, p := range l.state().Recent {
			if p.Unscheduled || !p.Started.IsZero() {
				l.t.Error("never ran, but is listed as started", p)
			}
		}
	}
	release()
	eventually(l.t, "the places", func() bool { return len(loadHistory(l.dir+"/history.json").Places) == 3*n })
}

// retried starts a stopped command again when nothing holds it back.
func retried(l *lab) {
	_, release := l.block()
	first := l.cmd("make", "again")
	l.launch(first)
	l.queued(first.Process.Pid)
	time.Sleep(1100 * time.Millisecond)
	must(l.t, first.Process.Signal(unix.SIGTERM))
	first.Wait()
	release()
	eventually(l.t, "an empty queue", func() bool { return len(l.state().Jobs) == 0 })
	second := l.cmd("make", "again")
	l.output(second, "again")
	must(l.t, second.Run())
	if out := l.read("again"); out != "" {
		l.t.Error("it did not wait, and said ", out)
	}
}

// What the log says of a command that never ran is all that shows an agent that gave up.
func logged(l *lab) {
	_, release := l.block()
	first, second := l.cmd("make", "victim"), l.cmd("make", "victim")
	l.launch(first)
	l.queued(first.Process.Pid)
	l.launch(second)
	l.queued(second.Process.Pid)
	must(l.t, second.Process.Signal(unix.SIGTERM))
	second.Wait()
	l.waitFor("runs.jsonl", "victim")
	release()
	must(l.t, first.Wait())
	var runs []state.Run
	eventually(l.t, "three rows", func() bool {
		runs = nil
		for line := range strings.Lines(l.read("runs.jsonl")) {
			var r state.Run
			must(l.t, json.Unmarshal([]byte(line), &r))
			runs = append(runs, r)
		}
		return len(runs) == 3
	})
	for i, r := range runs { // the copy ends first, and the block before the command that waited for it
		if r.Stopped != (i == 0) || r.Copy != (i == 0) || (r.Reason == "") != (i == 1) || r.Submitted.IsZero() || r.Agent != "Codex" {
			l.t.Errorf("row %d: %+v", i, r)
		}
	}
	if runs[0].Exit != 143 || runs[0].Peak != 0 || runs[2].Wait <= 0 {
		l.t.Errorf("%+v", runs)
	}
}

func leftover(l *lab) {
	c := l.cmd("make", "leave")
	must(l.t, c.Run())
	defer func() {
		pid, _ := strconv.Atoi(strings.TrimSpace(l.read("left")))
		if pid > 1 {
			unix.Kill(pid, unix.SIGKILL)
		}
	}()
	end := time.Now()
	eventually(l.t, "the end of the job", func() bool { return len(l.state().Recent) == 1 })
	took := l.state().Recent[0]
	if waited := time.Since(end); waited > 7*time.Second || took.Ended.Sub(took.Started) > 2500*time.Millisecond {
		l.t.Errorf("an idle helper held the job for %v, and it counts as %v", waited, took.Ended.Sub(took.Started))
	}
}

func delegated(l *lab) {
	must(l.t, os.Symlink("himem", l.dir+"/bin/docker"))
	must(l.t, os.WriteFile(l.dir+"/real/docker", []byte("#!/bin/sh\necho $$ > docker\nexec sleep 60\n"), 0700))
	c := l.cmd("make", "image")
	in, err := c.StdinPipe()
	must(l.t, err)
	l.launch(c)
	delegates := func() bool { jobs := l.state().Jobs; return len(jobs) == 1 && jobs[0].Delegates }
	eventually(l.t, "a job whose work is in Docker", delegates)
	number := func(name string) (pid int) {
		eventually(l.t, name, func() bool { pid, _ = strconv.Atoi(strings.TrimSpace(l.read(name))); return pid > 1 })
		return pid
	}
	must(l.t, unix.Kill(number("docker"), unix.SIGTERM))
	eventually(l.t, "the end of that work", func() bool { return len(l.state().Jobs) == 1 && !delegates() })
	in.Close()
	c.Wait()

	for _, how := range []string{"behind", "become"} {
		must(l.t, os.Remove(l.dir+"/docker"))
		c := l.cmd("make", how)
		l.launch(c)
		if how == "behind" {
			c.Wait()
			time.Sleep(2 * often) // longer than an idle helper keeps a job
		}
		eventually(l.t, "a job whose work is in Docker, make "+how, delegates)
		must(l.t, unix.Kill(number("docker"), unix.SIGTERM))
		eventually(l.t, "its end", func() bool { return len(l.state().Jobs) == 0 || !delegates() })
		if how == "become" {
			c.Wait()
		}
	}
}
