package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/words"
)

func TestTextNeverLooksLikeADenial(t *testing.T) {
	for _, text := range []string{usage, complaint(&os.PathError{Op: "open", Path: "x", Err: os.ErrPermission})} {
		if phrase := words.Denial.FindString(text); phrase != "" {
			t.Errorf("%q in %s", phrase, text)
		}
	}
}

func TestOnlyALabTakesCommands(t *testing.T) {
	if _, err := open(t.TempDir()); err == nil {
		t.Error("an ordinary folder passed for a lab")
	}
	for _, name := range []string{"", "../x", "a/b", "A", "-a", "a b", "evidence"} {
		if err := up(name); err == nil {
			t.Errorf("%q passed for a name", name)
		}
	}
}

func TestCallersAtOnceGetTheirOwnRun(t *testing.T) {
	l := lab{root: t.TempDir()}
	if err := os.Mkdir(l.at("evidence"), 0o700); err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			if _, err := l.record("codex"); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	if got := len(l.runs()); got != 20 {
		t.Errorf("20 callers got %d runs", got)
	}
}

func TestARunWithoutItsProcessHasNoGroup(t *testing.T) {
	r := runRecord{t.TempDir()}
	if _, ok := r.groupIfStillOurs(); ok {
		t.Error("a run that has not begun has a group")
	}
	const longAgo = 1
	if err := r.write("process", fmt.Sprint(os.Getpid(), longAgo)); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.groupIfStillOurs(); ok {
		t.Error("a process that took the number of the old one passed for it")
	}
}

func TestScreen(t *testing.T) {
	for name, c := range map[string]struct{ output, want string }{
		"a line is longestRedraw again": {"\x1b[1;1Hlong line\x1b[K\x1b[1;1Hnew\x1b[K", "new"},
		"colours do not show":           {"\x1b[2;3H\x1b[32m▓ ok\x1b[m", "\n  ▓ ok"},
		"bold red is not a move":        {"\x1b[2;1Hab \x1b[1;31mred\x1b[m c", "\nab red c"},
		"nothing wraps":                 {"\x1b[1;1H1234567890abc", "1234567890"},
		"a code that has yet to end":    {"ok\x1b[1;", "ok"},
		"the other screen comes back":   {"$ top\r\n\x1b[?1049h\x1b[3;1Hdashboard\x1b[?1049ldone", "$ top\ndone"},
	} {
		if got, err := screen([]byte(c.output), 10, 3); err != nil || got != c.want {
			t.Errorf("%s: got %q, %v, want %q", name, got, err, c.want)
		}
	}
	if _, err := screen([]byte("\x1b[5A"), 10, 3); err == nil || !strings.Contains(err.Error(), "[5A") {
		t.Errorf("a code that it does not know: %v", err)
	}
}

func TestAnArrowIsOneKey(t *testing.T) {
	got := oneKey.FindAllString("?\x1b[A\x1b[1;5C\x1bOP\x1bqé\n", -1)
	want := []string{"?", "\x1b[A", "\x1b[1;5C", "\x1bOP", "\x1b", "q", "é", "\n"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUnlockStaysInTheFolder(t *testing.T) {
	other, inside := t.TempDir(), t.TempDir()
	outside, alsoInside := filepath.Join(other, "outside"), filepath.Join(other, "also-inside")
	link := filepath.Join(inside, "link")
	locked := filepath.Join(inside, "folder", "file")
	if err := errors.Join(writeFile(outside, nil, 0o400), writeFile(alsoInside, nil, 0o400), writeFile(locked, nil, 0o400),
		os.Symlink(outside, link), exec.Command("/usr/bin/chflags", "-h", "uchg", link).Run(),
		os.Link(alsoInside, filepath.Join(inside, "same-file")),
		unix.Chflags(locked, unix.UF_IMMUTABLE), os.Chmod(filepath.Dir(locked), 0)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(unlock(inside), os.RemoveAll(inside)); err != nil {
		t.Errorf("the folder cannot be removed: %v", err)
	}
	for _, path := range []string{outside, alsoInside} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o400 {
			t.Errorf("%s changed: %v, %v", path, info, err)
		}
	}
}

func TestDownWaitsForARunThatHasYetToBegin(t *testing.T) {
	l := lab{root: t.TempDir()}
	if err := os.Mkdir(l.at("evidence"), 0o700); err != nil {
		t.Fatal(err)
	}
	start, err := l.makeDownWait()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.lock(unix.LOCK_EX | unix.LOCK_NB); !errors.Is(err, unix.EWOULDBLOCK) {
		t.Errorf("down did not have to wait: %v", err)
	}
	start.Close()
	down, err := l.lock(unix.LOCK_EX | unix.LOCK_NB)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.at(leaving), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	down.Close()
	if _, err := l.makeDownWait(); err == nil {
		t.Error("a run began in a lab that down is removing")
	}
}
