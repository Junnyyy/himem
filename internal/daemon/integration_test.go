package daemon

import (
	"context"
	"fmt"
	"hash/fnv"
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
  block|hold) read line; exit 0 ;;
  side) echo "effect"; read line; exit 0 ;;
  lines) printf '1\n2\n3\n4\n5\n'; exit 7 ;;
  json) echo '{"ok":true}' ;;
  fail) exit 23 ;;
  nested) for i in 1 2 3 4; do cargo test & done; wait ;;
  orphan) cargo test child <&3 & while ! test -f child; do sleep .01; done ;;
  test) if test "$2" = child; then echo $$ > child; read line; echo done > finished; fi ;;
  send) exec dd if=/dev/zero bs=65536 count=16 2>/dev/null ;;
  receive) exec wc -c ;;
  check) read line; echo "$$:$line:$MARK:$PWD" >&3 ;;
esac
exit 0
`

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
		"pipe": pipeline, "head": head, "burst": burst, "exec": execution, "stderr": stderr, "bypass": bypass,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, err := filepath.EvalSymlinks(files(t))
			must(t, err)
			l := &lab{t: t, dir: root}
			must(t, os.Link(bin, root+"/bin/himem"))
			for _, tool := range []string{"make", "cargo"} {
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
	ctx, cancel := context.WithTimeout(l.t.Context(), 40*time.Second)
	l.t.Cleanup(cancel)
	c := exec.CommandContext(ctx, l.dir+"/bin/"+tool, args...)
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
	if j := l.queued(retry.Process.Pid); !j.Submitted.Equal(old.Submitted) {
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

func stderr(l *lab) {
	for _, full := range []bool{true, false} {
		r, w, err := os.Pipe()
		must(l.t, err)
		defer w.Close()
		if full {
			defer r.Close()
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
