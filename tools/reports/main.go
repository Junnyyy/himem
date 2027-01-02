package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top"
	"github.com/Junnyyy/himem/internal/words"
)

const usage = `use one of these:
  go run ./tools/reports add FILE                     saves a tester's report without its private words
  go run ./tools/reports show NAME ["29 Dec 15:00"]   explains a saved report, or what happened around that time
  go run ./tools/reports show NAME hours              prints totals for each hour and each version of himem, and its longest runs
  go run ./tools/reports show NAME replay             starts its commands again with this checkout's scheduling, and prints totals
  go run ./tools/reports hooks                        keeps reports out of the commits and pushes of this clone`

type Report struct {
	Made, Booted      time.Time
	Himem, Mac, MacOS string
	Cores             int
	GB                float64
	Failed            []string
	State             *state.State `json:",omitempty"`
	Runs              []state.Run
	Damaged           int
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "reports:", complaint(err))
		os.Exit(1)
	}
}

// complaint replaces the words that macOS has for a closed file, because Codex takes them for a
// sandbox denial and runs the command again.
func complaint(err error) string {
	return words.Denial.ReplaceAllString(err.Error(), "macOS refuses access")
}

func run(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	store := filepath.Join(home, "himem-reports")
	switch {
	case len(args) == 1 && args[0] == "hooks":
		return hooks(os.Stdout, ".")
	case len(args) == 2 && args[0] == "add":
		return add(os.Stdout, ".", store, args[1])
	case len(args) == 2 && args[0] == "show":
		return show(os.Stdout, store, args[1], "")
	case len(args) == 3 && args[0] == "show":
		return show(os.Stdout, store, args[1], args[2])
	}
	return errors.New(usage)
}

func add(out io.Writer, repo, store, file string) error {
	if err := hooks(out, repo); err != nil {
		return err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		if named := (*fs.PathError)(nil); errors.As(err, &named) {
			err = named.Err
		}
		return fmt.Errorf("cannot read the file that you gave: %w", err)
	}
	r, err := parse(raw)
	if err != nil {
		return err
	}
	replaced := scrub(&r)
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	name := fmt.Sprintf("%s-%x", r.Made.Format("2006-01-02"), sum[:3])
	path := filepath.Join(store, name+".json")
	if err := os.MkdirAll(store, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(store, 0o700); err != nil {
		return err
	}
	if err := save(path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved %s\n", path)
	fmt.Fprintf(out, "Commands: %d. Damaged lines: %d. Different words replaced: %d.\n", len(r.Runs), r.Damaged, replaced)
	fmt.Fprintln(out, "The file that you gave is unchanged and still holds everything.")
	fmt.Fprintf(out, "Next: go run ./tools/reports show %s\n", name)
	return nil
}

const (
	guardHeader = "#!/bin/sh\n# himem guard: "
	hookMode    = 0o755 // git skips a hook that it cannot execute
)

// Git shares the hooks directory across worktrees, including older branches.
func hooks(out io.Writer, repo string) error {
	git := func(args ...string) string {
		out, _ := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
		return strings.TrimSpace(string(out))
	}
	top, dir := git("rev-parse", "--show-toplevel"), git("rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if top == "" || dir == "" {
		return errors.New("run this in your clone of himem, whose git hooks keep reports out of commits")
	}
	if shared := filepath.Join(git("rev-parse", "--path-format=absolute", "--git-common-dir"), "hooks"); dir != shared {
		return fmt.Errorf("git takes its hooks from %q, which can belong to other repositories. "+
			"Run `git config core.hooksPath %q` to give this clone its own, and try again", dir, shared)
	}
	texts := map[string][]byte{}
	for _, name := range []string{"guard", "pre-commit", "pre-push"} {
		text, err := os.ReadFile(filepath.Join(top, ".githooks", name))
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		now, err := os.ReadFile(path)
		if _, absent := os.Lstat(path); !errors.Is(absent, fs.ErrNotExist) && (err != nil || !bytes.HasPrefix(now, []byte(guardHeader))) {
			return fmt.Errorf("%s is a hook of your own. Move it away and try again", path)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != hookMode || !bytes.Equal(now, text) {
			texts[name] = text
		}
	}
	for name, text := range texts {
		if err := save(filepath.Join(dir, name), text, hookMode); err != nil {
			return err
		}
	}
	if len(texts) > 0 {
		fmt.Fprintf(out, "Put the guard in %s. It keeps reports out of commits and pushes.\n", dir)
	}
	return nil
}

func save(path string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

var machineLine = regexp.MustCompile(`^himem (\S*) on (.*), (\d+) cores, ([\d.]+) GB, macOS (.*)$`)

func parse(text []byte) (Report, error) {
	var r Report
	bad := errors.New("this is not a himem report: it lacks the first line of one, or the RUNS heading")
	all := strings.ReplaceAll(strings.TrimPrefix(string(text), "\ufeff"), "\r\n", "\n")
	_, all, found := strings.Cut("\n"+all, "\nhimem report, ")
	if !found {
		return r, bad
	}
	head, runs, found := strings.Cut(all, "\nRUNS, ")
	if !found {
		return r, bad
	}
	made, rest, _ := strings.Cut(head, "\n")
	var err error
	if r.Made, err = time.Parse("2 January 2006, 15:04", strings.TrimSpace(made)); err != nil {
		return r, bad
	}
	line, _, _ := strings.Cut(rest, "\n")
	if m := machineLine.FindStringSubmatch(line); m != nil {
		r.Himem, r.Mac, r.MacOS = m[1], m[2], m[5]
		r.Cores, _ = strconv.Atoi(m[3])
		if gb, err := strconv.ParseFloat(m[4], 64); err == nil {
			r.GB = gb
		}
	}
	if _, started, found := strings.Cut(rest, "\n"+top.StartedLine); found {
		started, _, _ = strings.Cut(started, "\n")
		r.Booted, _ = time.Parse(top.StartedLayout, started)
	}
	_, checks, _ := strings.Cut(rest, "\nINSTALLATION\n")
	checks, now, _ := strings.Cut(checks, "\nSTATE\n")
	for line := range strings.Lines(checks) {
		if strings.HasPrefix(line, "FAIL") {
			r.Failed = append(r.Failed, strings.TrimSpace(line))
		}
	}
	var s state.State
	if now = strings.TrimSpace(now); json.Unmarshal([]byte(now), &s) == nil {
		r.State = &s
	} else if strings.HasPrefix(now, "{") {
		r.Damaged++
	}
	_, runs, _ = strings.Cut(runs, "\n")
	for line := range strings.Lines(runs) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "{") {
			continue
		}
		var run state.Run
		if json.Unmarshal([]byte(line), &run) != nil || run.Command == "" {
			r.Damaged++
			continue
		}
		r.Runs = append(r.Runs, run)
	}
	return r, nil
}
