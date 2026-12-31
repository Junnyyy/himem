package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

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
