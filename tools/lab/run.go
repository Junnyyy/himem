package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
)

type way struct {
	agentVariable       string
	flag                string
	pathFromSessionHook bool
}

var ways = map[string]way{
	"claude":   {agentVariable: "CLAUDECODE=1", flag: "-c", pathFromSessionHook: true},
	"codex":    {agentVariable: "CODEX_THREAD_ID=lab", flag: "-lc"},
	"opencode": {agentVariable: "OPENCODE=1", flag: "-c"},
	"person":   {flag: "-c"},
}

const (
	detach = "detach"
	act    = "act"
)

type runRecord struct{ dir string }

func (r runRecord) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(r.dir, name))
	return strings.TrimRight(string(data), "\n")
}

func (r runRecord) write(name, text string) error {
	return os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600)
}

func (r runRecord) number() string { return filepath.Base(r.dir) }

func (l lab) runs() []runRecord {
	dirs, _ := filepath.Glob(l.at("evidence", "[0-9]*"))
	var runs []runRecord
	for _, dir := range dirs {
		runs = append(runs, runRecord{dir})
	}
	return runs
}

func (l lab) record(who string) (runRecord, error) {
	for n := 1; ; n++ {
		r := runRecord{l.at("evidence", strconv.Itoa(n))}
		if err := os.Mkdir(r.dir, 0o700); err == nil {
			return r, r.write("agent", who+"\n")
		} else if !errors.Is(err, fs.ErrExist) {
			return r, err
		}
	}
}

func (l lab) environment(more ...string) []string {
	return append([]string{"HOME=" + l.home(), "PATH=" + systemPath, "TMPDIR=" + l.at("home", "tmp"),
		"USER=" + os.Getenv("USER"), "LOGNAME=" + os.Getenv("USER"), "SHELL=/bin/zsh", "LANG=en_US.UTF-8", "TERM=xterm-256color"}, more...)
}

func (l lab) start(who, command string) (runRecord, error) {
	if _, ok := ways[who]; !ok {
		return runRecord{}, fmt.Errorf("%q is not an agent of the lab. %s", who, usage)
	}
	downWaits, err := l.makeDownWait()
	if err != nil {
		return runRecord{}, err
	}
	defer downWaits.Close()
	r, err := l.record(who)
	if err != nil {
		return r, err
	}
	if err := r.write("command", command+"\n"); err != nil {
		return r, err
	}
	cmd := exec.Command(l.at("agents", who), detach, l.root, r.dir)
	cmd.ExtraFiles = []*os.File{downWaits}
	if out, err := cmd.CombinedOutput(); err != nil {
		return r, fmt.Errorf("start %s: %w %s", who, err, out)
	}
	if !r.begins() {
		return r, fmt.Errorf("run %s did not begin", r.number())
	}
	return r, nil
}

func inheritedLock() *os.File {
	const firstExtraFile = 3
	return os.NewFile(firstExtraFile, "lock")
}

func leaveCaller(exe string, args []string) error {
	cmd := exec.Command(exe, append([]string{act}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.ExtraFiles = []*os.File{inheritedLock()}
	return cmd.Start()
}

func actAs(root, dir string) error {
	signalsThatEndTheShellToo := make(chan os.Signal, 1)
	signal.Notify(signalsThatEndTheShellToo, unix.SIGHUP, unix.SIGINT, unix.SIGTERM)
	waitUntilOutsideTheCallersSession()
	r := runRecord{dir}
	if err := r.recordProcess(); err != nil {
		return errors.Join(err, r.write("exit", "never started: "+err.Error()))
	}
	if err := inheritedLock().Close(); err != nil {
		return err
	}
	end, err := (lab{root, filepath.Base(root)}).shell(r)
	if err != nil {
		end = "never started: " + err.Error()
	}
	if err := r.write("exit.part", end); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dir, "exit.part"), filepath.Join(dir, "exit")); err != nil {
		return err
	}
	leadGroupUntilOthersEnd()
	return nil
}

func waitUntilOutsideTheCallersSession() {
	const launchd = 1
	for os.Getppid() != launchd {
		time.Sleep(time.Millisecond)
	}
}

func leadGroupUntilOthersEnd() {
	for {
		members, _ := exec.Command("/usr/bin/pgrep", "-g", strconv.Itoa(os.Getpid())).Output()
		if len(strings.Fields(string(members))) <= 1 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (l lab) shell(r runRecord) (end string, err error) {
	w, prelude := ways[r.read("agent")], ""
	env := l.environment()
	if w.agentVariable != "" {
		env = l.environment(w.agentVariable)
	}
	if w.pathFromSessionHook {
		if prelude, err = l.beginSession(r, env); err != nil {
			return "", err
		}
	}
	stdout, err := os.Create(filepath.Join(r.dir, "stdout"))
	if err != nil {
		return "", err
	}
	stderr, err := os.Create(filepath.Join(r.dir, "stderr"))
	if err != nil {
		return "", err
	}
	cmd := exec.Command("/bin/zsh", w.flag, prelude+r.read("command"))
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = l.at("home", "project"), env, stdout, stderr
	began := time.Now()
	err = cmd.Run()
	if _, ended := errors.AsType[*exec.ExitError](err); err != nil && !ended {
		return "", err
	}
	if err := r.write("took", time.Since(began).Round(10*time.Millisecond).String()); err != nil {
		return "", err
	}
	if status := cmd.ProcessState.Sys().(syscall.WaitStatus); status.Signaled() {
		return "signal " + strconv.Itoa(int(status.Signal())), nil
	}
	return strconv.Itoa(cmd.ProcessState.ExitCode()), nil
}

// beginSession does what Claude Code does at the start of a session: it runs the hooks of
// settings.json, and later puts what they wrote to the env file in front of each command.
func (l lab) beginSession(r runRecord, env []string) (prelude string, err error) {
	data, err := os.ReadFile(l.at("home", ".claude", "settings.json"))
	if err != nil {
		return "", err
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return "", err
	}
	envFile := filepath.Join(r.dir, "claude-env")
	for _, group := range settings.Hooks["SessionStart"] {
		for _, hook := range group.Hooks {
			cmd := exec.Command("/bin/sh", "-c", hook.Command)
			cmd.Dir, cmd.Env = l.at("home", "project"), append(slices.Clone(env), "CLAUDE_ENV_FILE="+envFile)
			cmd.Stdin = strings.NewReader(`{"session_id":"lab","source":"startup"}`)
			out, err := cmd.CombinedOutput()
			if err := errors.Join(err, r.write("session-text", string(out))); err != nil {
				return "", fmt.Errorf("session hook: %w", err)
			}
		}
	}
	return r.read("claude-env") + "\n", nil
}

func (r runRecord) groupIfStillOurs() (pid int, ok bool) {
	var start uint64
	if _, err := fmt.Sscan(r.read("process"), &pid, &start); err != nil {
		return 0, false
	}
	now, err := mac.ReadUsage(pid)
	return pid, err == nil && now.Start == start
}

func (l lab) wait(number string) error {
	for _, r := range l.runs() {
		if r.number() == number {
			return r.finish()
		}
	}
	return fmt.Errorf("there is no run %s", number)
}

func (r runRecord) recordProcess() error {
	self, err := mac.ReadUsage(os.Getpid())
	if err != nil {
		return err
	}
	return r.write("process", fmt.Sprintf("%d %d", os.Getpid(), self.Start))
}

func (r runRecord) begins() bool {
	return eventually(10*time.Second, func() bool { return r.read("process") != "" || r.ended() })
}

func (r runRecord) ended() bool { return r.read("exit") != "" }

func (r runRecord) finish() error {
	r.begins()
	for !r.ended() {
		if _, on := r.groupIfStillOurs(); !on && !r.ended() {
			r.print("no exit status, because the process that records it was killed too")
			return errors.New("the run did not end by itself")
		}
		time.Sleep(50 * time.Millisecond)
	}
	end := "exit " + r.read("exit")
	if took := r.read("took"); took != "" {
		end += " after " + took
	}
	r.print(end)
	return nil
}

func (r runRecord) glance() error {
	if eventually(3*time.Second, r.ended) {
		return r.finish()
	}
	r.print("not ended yet. LAB wait " + r.number() + " waits for it")
	return nil
}

func (r runRecord) print(end string) {
	fmt.Printf("run %s, %s: %s\n", r.number(), r.read("agent"), r.read("command"))
	for _, stream := range []string{"stdout", "stderr"} {
		text, _ := os.ReadFile(filepath.Join(r.dir, stream))
		if len(text) == 0 {
			continue
		}
		fmt.Printf("--- %s\n%s", stream, text)
		if !bytes.HasSuffix(text, []byte("\n")) {
			fmt.Println()
		}
	}
	fmt.Println("--- " + end)
}

func (l lab) stopRuns() error {
	for _, r := range l.runs() {
		group, on := r.groupIfStillOurs()
		if !on {
			continue
		}
		_ = unix.Kill(-group, unix.SIGTERM)
		if !eventually(3*time.Second, func() bool { return !alive(group) }) {
			_ = unix.Kill(-group, unix.SIGKILL)
			if !eventually(3*time.Second, func() bool { return !alive(group) }) {
				return fmt.Errorf("process group %d of run %s does not end", group, r.number())
			}
		}
	}
	return nil
}
