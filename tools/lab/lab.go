package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

const systemPath = "/usr/bin:/bin:/usr/sbin:/sbin"

const makefile = `hold:
	@touch holding
	@perl -e 'while (-e "holding") { my $$end = (times)[0] + .01; 1 while (times)[0] < $$end; select undef, undef, undef, .04 }'

quick-%:
	@echo "$@ ran"

fail-%:
	@echo "$@ went wrong" >&2; exit 23
`

var homeFiles = map[string]string{
	".claude/settings.json": "{\n  \"model\": \"opus\"\n}\n",
	".codex/AGENTS.md":      "# My rules\n\nWrite short commits.\n",
	".zshenv":               "export MINE=kept\n",
	".gitignore":            "/project/\n/tmp/\n",
	"project/Makefile":      makefile,
}

type lab struct{ root, name string }

func (l lab) at(elem ...string) string { return filepath.Join(append([]string{l.root}, elem...)...) }
func (l lab) home() string             { return l.at("home") }
func (l lab) label() string            { return "dev.himem.lab." + l.name }
func (l lab) service() string          { return fmt.Sprintf("gui/%d/%s", os.Getuid(), l.label()) }
func (l lab) installed() string        { return l.at("home", ".himem", "bin", "himem") }

func open(root string) (lab, error) {
	if _, err := os.Lstat(filepath.Join(root, "evidence")); err != nil {
		return lab{}, errors.New("this command is not in a lab. " + usage)
	}
	return lab{root, filepath.Base(root)}, nil
}

func up(name string) error {
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`).MatchString(name) || name == "evidence" {
		return errors.New("a name has lower-case letters, digits and hyphens only, and is not evidence")
	}
	module, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return err
	}
	source := filepath.Dir(strings.TrimSpace(string(module)))
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	labs := filepath.Join(cache, "himem-lab")
	l := lab{filepath.Join(labs, name), name}
	if _, err := os.Lstat(l.root); err == nil {
		return l.taken()
	}
	evidence := filepath.Join(labs, "evidence", name+"-"+time.Now().Format("20060102-150405.000000"))
	if err := errors.Join(os.MkdirAll(filepath.Dir(evidence), 0o700), os.Mkdir(evidence, 0o700)); err != nil {
		return err
	}
	if err := l.assemble(evidence, source); err != nil {
		return errors.Join(err, os.RemoveAll(evidence))
	}
	if err := l.furnish(); err != nil {
		return errors.Join(err, l.down())
	}
	fmt.Printf("\nThe lab is ready.\nLAB=%s\nEvidence: %s\n", l.at("lab"), evidence)
	return nil
}

func (l lab) taken() error {
	return fmt.Errorf("there is a lab %s already. Choose another name, or if it is yours, remove it with %s down", l.name, l.at("lab"))
}

// assemble moves the lab into place when all its files exist, so down can remove an up that was
// killed at any moment. Until then everything is with the evidence.
func (l lab) assemble(evidence, source string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	self, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	himem, err := l.build(source, evidence)
	if err != nil {
		return err
	}
	draft := lab{filepath.Join(evidence, "draft"), l.name}
	programs := map[string][]byte{"lab": self, "himem": himem}
	for name := range ways {
		programs[filepath.Join("agents", name)] = self
	}
	for name, program := range programs {
		if err := writeFile(draft.at(name), program, 0o700); err != nil {
			return err
		}
	}
	for name, text := range homeFiles {
		if err := writeFile(filepath.Join(draft.home(), name), []byte(text), 0o600); err != nil {
			return err
		}
	}
	if err := errors.Join(os.Symlink(source, draft.at("source")), os.Symlink(evidence, draft.at("evidence"))); err != nil {
		return err
	}
	err = os.Rename(draft.root, l.root)
	if errors.Is(err, fs.ErrExist) {
		return l.taken()
	}
	return err
}

func writeFile(path string, data []byte, mode fs.FileMode) error {
	return errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, data, mode))
}

func (l lab) furnish() error {
	for _, step := range []string{
		"mkdir -p ~/tmp && git init -q && cd && git init -q && git add -A && git -c user.name=lab -c user.email=lab@localhost commit -qm before",
		quote(l.at("himem")) + " install",
	} {
		if err := l.must("person", step); err != nil {
			return err
		}
	}
	if err := l.makeHoldBlockOthers(); err != nil {
		return fmt.Errorf("teach himem what make hold needs: %w", err)
	}
	return l.check()
}

func (l lab) build(source, evidence string) ([]byte, error) {
	dir, err := os.MkdirTemp(evidence, "build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	himem := filepath.Join(dir, "himem")
	const sameForEveryCommit = "-buildvcs=false"
	cmd := exec.Command("go", "build", "-trimpath", sameForEveryCommit, "-ldflags", "-X main.label="+l.label(), "-o", himem, ".")
	cmd.Dir, cmd.Env, cmd.Stderr = source, append(os.Environ(), "CGO_ENABLED=0"), os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("build himem: %w", err)
	}
	return os.ReadFile(himem)
}

func (l lab) must(agent, command string) error {
	r, err := l.start(agent, command)
	if err != nil {
		return err
	}
	if err := r.finish(); err != nil {
		return err
	}
	if end := r.read("exit"); end != "0" {
		return fmt.Errorf("%s ended with %s", command, end)
	}
	return nil
}

func (l lab) makeHoldBlockOthers() error {
	const lesson = "make hold & until test -e holding; do sleep .1; done; rm holding; wait"
	if err := l.must("codex", lesson); err != nil {
		return err
	}
	learned := func() bool { _, records, err := l.history(); return err == nil && len(records) > 0 }
	if !eventually(10*time.Second, learned) {
		return errors.New("history.json has no record of it")
	}
	if err := l.stopDaemonSoThatItKeepsTheEdit(); err != nil {
		return err
	}
	if err := l.pretendThatHoldNeedsMoreThanThisMacHas(); err != nil {
		return err
	}
	const startsTheDaemon = "make quick-first"
	return l.must("codex", startsTheDaemon)
}

func (l lab) historyPath() string { return l.at("home", ".himem", "history.json") }

func (l lab) history() (all map[string]json.RawMessage, records map[string]sched.Record, err error) {
	data, err := os.ReadFile(l.historyPath())
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, nil, err
	}
	return all, records, json.Unmarshal(all["Records"], &records)
}

func (l lab) pretendThatHoldNeedsMoreThanThisMacHas() error {
	all, records, err := l.history()
	if err != nil {
		return err
	}
	_, ram, err := mac.Capacity()
	if err != nil {
		return err
	}
	tooMuch, long := 2*ram, 10*time.Minute
	for key, record := range records {
		if coversOtherTargets := strings.Contains(key, "family/"); coversOtherTargets {
			continue
		}
		for i := range record.Runs {
			record.Runs[i].Peak, record.Runs[i].Duration = tooMuch, long
		}
		for i := range record.Peaks {
			record.Peaks[i].Bytes = tooMuch
		}
	}
	if all["Records"], err = json.Marshal(records); err != nil {
		return err
	}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return os.WriteFile(l.historyPath(), data, 0o600)
}

func (l lab) stopDaemonSoThatItKeepsTheEdit() error {
	if out, err := exec.Command("/bin/launchctl", "kill", "SIGTERM", l.service()).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl kill: %w %s", err, out)
	}
	if !eventually(10*time.Second, func() bool { return !strings.Contains(l.job(), "\tpid = ") }) {
		return errors.New("the daemon did not stop")
	}
	return nil
}

func (l lab) job() string {
	out, _ := exec.Command("/bin/launchctl", "print", l.service()).Output()
	return string(out)
}

func (l lab) check() error {
	evidence, err := l.evidence()
	if err != nil {
		return err
	}
	want, err := l.build(l.at("source"), evidence)
	if err != nil {
		return err
	}
	var problems []error
	report := func(ok bool, good, bad string) {
		if ok {
			fmt.Println("ok    " + good)
			return
		}
		fmt.Println("FAIL  " + bad)
		problems = append(problems, errors.New(bad))
	}
	got, _ := os.ReadFile(l.installed())
	report(bytes.Equal(got, want), "the lab runs the himem of this checkout", "himem is not installed in the lab, or it is not the himem of this checkout. Take the lab down and make a new one")
	report(strings.Contains(l.job(), l.installed()), "launchd starts the himem of the lab as "+l.label(), "launchd does not start the himem of the lab as "+l.label())
	if len(got) > 0 {
		problems = append(problems, l.must("person", "~/.himem/bin/himem doctor"))
	}
	return errors.Join(problems...)
}

func (l lab) evidence() (string, error) {
	evidence, err := os.Readlink(l.at("evidence"))
	if err != nil {
		return "", err
	}
	return evidence, os.MkdirAll(evidence, 0o700)
}

func (l lab) down() error {
	evidence, err := l.evidence()
	if err != nil {
		return err
	}
	noRunBegins, err := l.lock(unix.LOCK_EX)
	if err != nil {
		return err
	}
	defer noRunBegins.Close()
	if l.gone() {
		return errors.New("another down has removed this lab")
	}
	if err := l.stopRuns(); err != nil {
		return err
	}
	if left := l.escapedProcesses(); left != "" {
		return fmt.Errorf("these processes left their run and still use the lab. Stop them, then repeat this command:\n%s", left)
	}
	if err := unlock(l.root); err != nil {
		return err
	}
	if err := os.WriteFile(l.at(leaving), nil, 0o600); err != nil {
		return err
	}
	cmd := exec.Command(l.at("himem"), "uninstall")
	cmd.Env = l.environment()
	out, err := cmd.CombinedOutput()
	if err := errors.Join(err, os.WriteFile(filepath.Join(evidence, "down.txt"), out, 0o600)); err != nil {
		return fmt.Errorf("himem uninstall: %w\n%s", err, out)
	}
	if l.job() != "" {
		return fmt.Errorf("launchd still knows %s. Run launchctl bootout %s", l.label(), l.service())
	}
	for _, commandLast := range []string{l.home(), l.root} {
		if err := os.RemoveAll(commandLast); err != nil {
			return err
		}
	}
	fmt.Printf("The lab %s is gone. Evidence: %s\n", l.name, evidence)
	return nil
}

const leaving = "leaving"

func (l lab) gone() bool {
	_, err := os.Lstat(l.at("evidence"))
	return err != nil
}

// share lasts until every process that has the file closes it. A run holds it until it has
// recorded its process, so that down, which locks the lab for itself, finds every run.
func (l lab) share() (*os.File, error) {
	folder, err := l.lock(unix.LOCK_SH)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(l.at(leaving)); err == nil || l.gone() {
		return nil, errors.Join(errors.New("down has begun to remove this lab, so nothing can run in it"), folder.Close())
	}
	return folder, nil
}

func (l lab) lock(how int) (*os.File, error) {
	folder, err := os.Open(l.root)
	if err != nil {
		return nil, err
	}
	for {
		if err = unix.Flock(int(folder.Fd()), how); err != unix.EINTR {
			break
		}
	}
	if err != nil {
		return nil, errors.Join(err, folder.Close())
	}
	return folder, nil
}

func unlock(folder string) error {
	return filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err == nil {
			err = unlockEntry(path, entry)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

func unlockEntry(path string, entry fs.DirEntry) error {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if hasNameElsewhere := !entry.IsDir() && stat.Nlink > 1; hasNameElsewhere {
		return nil
	}
	if stat.Flags&(unix.UF_IMMUTABLE|unix.UF_APPEND) != 0 {
		if out, err := exec.Command("/usr/bin/chflags", "-h", "nouchg,nouappnd", path).CombinedOutput(); err != nil {
			return fmt.Errorf("chflags: %w %s", err, out)
		}
	}
	if entry.IsDir() || entry.Type().IsRegular() {
		return os.Chmod(path, info.Mode().Perm()|0o700)
	}
	return nil
}

func (l lab) escapedProcesses() string {
	pids, _ := exec.Command("/usr/sbin/lsof", "-t", "+D", l.root).Output()
	var escaped []string
	for _, pid := range strings.Fields(string(pids)) {
		number, _ := strconv.Atoi(pid)
		process, _ := mac.ReadProcess(number)
		if process.Path != l.at("lab") && process.Path != l.installed() {
			escaped = append(escaped, pid)
		}
	}
	if len(escaped) == 0 {
		return ""
	}
	left, _ := exec.Command("/bin/ps", "-o", "pid=,command=", "-p", strings.Join(escaped, ",")).Output()
	return strings.TrimSpace(string(left))
}

func eventually(limit time.Duration, done func() bool) bool {
	for end := time.Now().Add(limit); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

func quote(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

func alive(group int) bool { return unix.Kill(-group, 0) == nil }
