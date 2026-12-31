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
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

const systemPath = "/usr/bin:/bin:/usr/sbin:/sbin"

const makefile = `# hold works until someone deletes the file "holding". The lab taught himem that it needs twice the
# memory of this Mac, so every other command that himem does not know waits for it.
hold:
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
	himem, err := l.build(source)
	if err != nil {
		return err
	}
	evidence := filepath.Join(labs, "evidence", name+"-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(l.root, 0o700); err != nil {
		_ = os.Remove(evidence)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("there is a lab %s already. Choose another name, or if it is yours, remove it with %s down", name, l.at("lab"))
		}
		return err
	}
	if err := l.furnish(evidence, source, himem); err != nil {
		return errors.Join(err, l.down())
	}
	fmt.Printf("\nThe lab is ready.\nLAB=%s\nEvidence: %s\n", l.at("lab"), evidence)
	return nil
}

func (l lab) furnish(evidence, source string, himem []byte) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	self, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	if err := l.makeRemovable(evidence, self); err != nil {
		return err
	}
	if err := errors.Join(
		os.Symlink(source, l.at("source")),
		os.WriteFile(l.at("himem"), himem, 0o700),
		l.copyUnderAgentNames(self),
	); err != nil {
		return err
	}
	for name, text := range homeFiles {
		path := filepath.Join(l.home(), name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			return err
		}
	}
	for _, step := range []string{
		"mkdir -p ~/tmp && git init -q && cd && git init -q && git add -A && git -c user.name=lab -c user.email=lab@localhost commit -qm before",
		quote(l.at("himem")) + " install",
	} {
		if err := l.must("person", step); err != nil {
			return err
		}
	}
	if err := l.teach(); err != nil {
		return fmt.Errorf("teach himem what make hold needs: %w", err)
	}
	return l.check()
}

// makeRemovable writes the two files that down needs.
func (l lab) makeRemovable(evidence string, self []byte) error {
	return errors.Join(os.Symlink(evidence, l.at("evidence")), os.WriteFile(l.at("lab"), self, 0o700))
}

func (l lab) copyUnderAgentNames(self []byte) error {
	if err := os.Mkdir(l.at("agents"), 0o700); err != nil {
		return err
	}
	for name := range ways {
		if err := os.WriteFile(l.at("agents", name), self, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// build works outside the lab, because a compiler that outlives a killed up would make the folder
// of the lab again after down.
func (l lab) build(source string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "himem-lab-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	himem := filepath.Join(dir, "himem")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-X main.label="+l.label(), "-o", himem, ".")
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

// teach lets himem learn make hold from a real run, and then makes the lesson larger. Commands can
// then form a queue on every Mac, and nothing uses that memory.
func (l lab) teach() error {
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
	if err := l.enlargeHistory(); err != nil {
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

func (l lab) enlargeHistory() error {
	all, records, err := l.history()
	if err != nil {
		return err
	}
	_, ram, err := mac.Capacity()
	if err != nil {
		return err
	}
	for key, record := range records {
		if coversOtherTargets := strings.Contains(key, "family/"); coversOtherTargets {
			continue
		}
		for i := range record.Runs {
			record.Runs[i].Peak, record.Runs[i].Duration = 2*ram, 10*time.Minute
		}
		for i := range record.Peaks {
			record.Peaks[i].Bytes = 2 * ram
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
	want, err := l.build(l.at("source"))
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

func (l lab) down() error {
	evidence, err := os.Readlink(l.at("evidence"))
	if err != nil {
		return err
	}
	if err := l.stopRuns(); err != nil {
		return err
	}
	if _, err := os.Stat(l.at("himem")); err == nil {
		cmd := exec.Command(l.at("himem"), "uninstall")
		cmd.Env = l.environment()
		out, err := cmd.CombinedOutput()
		if err := errors.Join(err, os.WriteFile(filepath.Join(evidence, "down.txt"), out, 0o600)); err != nil {
			return fmt.Errorf("himem uninstall: %w\n%s", err, out)
		}
	}
	if l.job() != "" {
		return fmt.Errorf("launchd still knows %s. Run launchctl bootout %s", l.label(), l.service())
	}
	if err := os.RemoveAll(l.root); err != nil {
		return err
	}
	fmt.Printf("The lab %s is gone. Evidence: %s\n", l.name, evidence)
	return nil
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
