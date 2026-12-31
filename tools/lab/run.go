package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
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
	mark  string // the variable that himem knows the agent by
	flag  string
	hooks bool // the PATH comes from a session hook in settings.json
}

var ways = map[string]way{
	"claude":   {mark: "CLAUDECODE=1", flag: "-c", hooks: true},
	"codex":    {mark: "CODEX_THREAD_ID=lab", flag: "-lc"},
	"opencode": {mark: "OPENCODE=1", flag: "-c"},
	"person":   {flag: "-c"},
}

// The two steps between `LAB run` and the shell. himem takes the outermost agent among the
// ancestors of a command for its session. The one that called the lab must not be among them, so
// the process that acts as the agent first gets away from its caller.
const (
	detach = "detach"
	act    = "act"
)

// taken is one run of a command, and the folder with its evidence.
type taken struct{ dir string }

func (r taken) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(r.dir, name))
	return strings.TrimRight(string(data), "\n")
}

func (r taken) write(name, text string) error {
	return os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o600)
}

func (r taken) number() string { return filepath.Base(r.dir) }

func (l lab) runs() []taken {
	dirs, _ := filepath.Glob(l.at("evidence", "[0-9]*"))
	var runs []taken
	for _, dir := range dirs {
		runs = append(runs, taken{dir})
	}
	return runs
}

func (l lab) record(who string) (taken, error) {
	for n := 1; ; n++ {
		r := taken{l.at("evidence", strconv.Itoa(n))}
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

func (l lab) start(who, command string) (taken, error) {
	if _, ok := ways[who]; !ok {
		return taken{}, fmt.Errorf("%q is not an agent of the lab. %s", who, usage)
	}
	r, err := l.record(who)
	if err != nil {
		return r, err
	}
	if err := r.write("command", command+"\n"); err != nil {
		return r, err
	}
	// The name of the process is what himem goes by, so each agent has a copy with its name.
	agent := l.at("agents", who)
	if _, err := os.Stat(agent); err != nil {
		self, err := os.ReadFile(l.at("lab"))
		if err != nil {
			return r, err
		}
		if err := os.MkdirAll(l.at("agents"), 0o700); err != nil {
			return r, err
		}
		if err := os.WriteFile(agent, self, 0o700); err != nil {
			return r, err
		}
	}
	if out, err := exec.Command(agent, detach, l.root, r.dir).CombinedOutput(); err != nil {
		return r, fmt.Errorf("start %s: %w %s", who, err, out)
	}
	return r, nil
}

func leaveCaller(exe string, args []string) error {
	cmd := exec.Command(exe, append([]string{act}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func actAs(root, dir string) error {
	for os.Getppid() != 1 {
		time.Sleep(time.Millisecond)
	}
	r := taken{dir}
	self, err := mac.ReadUsage(os.Getpid())
	if err != nil {
		return r.write("exit", "never started: "+err.Error())
	}
	if err := r.write("process", fmt.Sprintf("%d %d", os.Getpid(), self.Start)); err != nil {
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
	// What the command left behind stays in this process group. The group has a sure owner for
	// down only as long as this process lives.
	for {
		others, _ := exec.Command("/usr/bin/pgrep", "-g", strconv.Itoa(os.Getpid())).Output()
		if len(strings.Fields(string(others))) <= 1 {
			return nil
		}
		time.Sleep(time.Second)
	}
}

func (l lab) shell(r taken) (end string, err error) {
	w, prelude := ways[r.read("agent")], ""
	env := l.environment()
	if w.mark != "" {
		env = l.environment(w.mark)
	}
	if w.hooks {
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
func (l lab) beginSession(r taken, env []string) (prelude string, err error) {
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

// group is the process group of the run, as long as the process that leads it is still the same.
func (r taken) group() (pid int, ok bool) {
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

func (r taken) ended() bool { return r.read("exit") != "" }

func (r taken) finish() error {
	begun := eventually(10*time.Second, func() bool { return r.read("process") != "" || r.ended() })
	for !r.ended() {
		if _, on := r.group(); !on && !r.ended() || !begun {
			r.print("no exit status, because the run was stopped from outside")
			return errors.New("the run did not end by itself")
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.print("exit " + r.read("exit") + " after " + cmp.Or(r.read("took"), "0s"))
	return nil
}

func (r taken) glance() error {
	if eventually(3*time.Second, r.ended) {
		return r.finish()
	}
	r.print("not ended yet. LAB wait " + r.number() + " waits for it")
	return nil
}

func (r taken) print(end string) {
	fmt.Printf("run %s, %s: %s\n", r.number(), r.read("agent"), r.read("command"))
	for _, stream := range []string{"stdout", "stderr"} {
		if text := r.read(stream); text != "" {
			fmt.Printf("--- %s\n%s\n", stream, text)
		}
	}
	fmt.Println("--- " + end)
}

// stopRuns ends what the runs left running, and nothing else.
func (l lab) stopRuns() error {
	for _, r := range l.runs() {
		group, on := r.group()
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
