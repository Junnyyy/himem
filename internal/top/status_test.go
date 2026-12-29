package top

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

func TestStatus(t *testing.T) {
	for name := range examples.All(noon) {
		text := status(example(t, name), noon, sam)
		golden(t, "status-"+name+".txt", text)
		page(t, name, text)
	}
}

// page checks what must hold for every text that an agent reads.
func page(t *testing.T, name, text string) {
	t.Helper()
	for line := range strings.Lines(text) {
		if n := width(strings.TrimSuffix(line, "\n")); n > 79 {
			t.Errorf("%s: %d columns in %q", name, n, line)
		}
	}
	if strings.Contains(text, "\x1b") {
		t.Errorf("%s holds a control code", name)
	}
	// Codex takes a failed command whose output holds one of these for a blocked one.
	// internal/setup checks its own text for the same list.
	for _, phrase := range []string{
		"sandbox", "permission denied", "operation not permitted", "read-only file system",
		"failed to write file", "seccomp", "landlock",
	} {
		if strings.Contains(strings.ToLower(text), phrase) {
			t.Errorf("%s holds %q", name, phrase)
		}
	}
}

func TestJSON(t *testing.T) {
	for _, name := range []string{"turns", "stopped"} {
		var b strings.Builder
		if err := writeJSON(&b, example(t, name), noon); err != nil {
			t.Fatal(err)
		}
		golden(t, "json-"+name+".json", b.String())
	}
}

func TestStatusWithoutAState(t *testing.T) {
	unreadable := himemDir(t, []byte("{}"))
	if err := os.Chmod(filepath.Join(unreadable, "state.json"), 0); err != nil {
		t.Fatal(err)
	}
	noMachine := examples.All(noon)["typical"]
	noMachine.Machine.RAM = 0
	for name, c := range map[string]struct {
		dir, want string
		answer    bool
	}{
		"not installed": {filepath.Join(t.TempDir(), "none"), "not set up", true},
		"never used":    {himemDir(t, nil), "has not scheduled a command yet", true},
		"empty file":    {himemDir(t, []byte{}), "damaged", false},
		"half a file":   {himemDir(t, encode(t, noMachine)[:200]), "damaged", false},
		"another shape": {himemDir(t, []byte(`{"Version":1,"Jobs":7}`)), "damaged", false},
		"no version":    {himemDir(t, []byte(`{}`)), "damaged", false},
		"no memory":     {himemDir(t, encode(t, noMachine)), "damaged", false},
		"newer":         {himemDir(t, []byte(`{"Version":2,"Jobs":{"a":1}}`)), "newer himem", false},
		"unreadable":    {unreadable, "cannot be read", false},
	} {
		var out, object strings.Builder
		err, jsonErr := Status(&out, c.dir, false), Status(&object, c.dir, true)
		text := out.String()
		if !c.answer {
			if err == nil || jsonErr == nil || text != "" || object.String() != "" {
				t.Errorf("%s: wrote %q and %q with errors %v and %v", name, text, &object, err, jsonErr)
				continue
			}
			text = err.Error()
		} else if err != nil || jsonErr != nil || !strings.Contains(object.String(), `"updated_at": null`) {
			t.Errorf("%s: %v, %v, %s", name, err, jsonErr, &object)
		}
		if !strings.Contains(text, c.want) {
			t.Errorf("%s: %q lacks %q", name, text, c.want)
		}
		page(t, name, fold("", text))
	}
}

func TestMissedExit(t *testing.T) {
	p := state.Past{Started: noon, Ended: noon, Exit: -1}
	if result, _, _ := outcome(p); result != "unknown" {
		t.Errorf("a missed exit reads %q", result)
	}
	var b strings.Builder
	if err := writeJSON(&b, state.State{Recent: []state.Past{p}}, noon); err != nil || !strings.Contains(b.String(), `"exit": null`) {
		t.Errorf("%v in %s", err, &b)
	}
}

func TestWhyTheStartIsNotKnown(t *testing.T) {
	waits := state.Job{Decision: sched.Decision{Reason: sched.NeedsMemory}}
	for want, e := range map[string]sched.Estimate{
		"not known, because `make` started without scheduling.":                      {},
		"not known, because `make` has no earlier run that tells how long it takes.": {Memory: 1},
		"not known, because `make` has run longer than any of its last runs.":        {Duration: 20, Times: [5]time.Duration{time.Second, 9 * time.Second}},
		"not known.": {Duration: 20, Times: [5]time.Duration{time.Second, 11 * time.Second}},
	} {
		runs := state.Job{Job: sched.Job{Started: noon.Add(-10 * time.Second), Estimate: e}, Command: "make"}
		if got := start(waits, state.State{Updated: noon}, []state.Job{runs}, noon); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestExpectedStart(t *testing.T) {
	j := state.Job{Decision: sched.Decision{Reason: sched.NeedsMemory, Wait: 98 * time.Second}}
	for age, want := range map[time.Duration]string{0: "in about 1m40s.", 30 * time.Second: "in about 1m10s.", 98 * time.Second: "any moment now."} {
		if got := start(j, state.State{Updated: noon}, nil, noon.Add(age)); got != want {
			t.Errorf("after %v: %q, want %q", age, got, want)
		}
	}
}

// A newer daemon can send a reason that this version does not know. It must not get a cause.
func TestUnknownReason(t *testing.T) {
	s := example(t, "typical")
	s.Jobs = s.Jobs[len(s.Jobs)-1:]
	// A first run explains an unknown start, but only for a reason that depends on it.
	first := s.Jobs[0]
	first.Started, first.ProgressAt = noon, noon
	s.Jobs[0].Decision = sched.Decision{Reason: "new", Position: 1}
	s.Jobs = append(s.Jobs, first)
	text := status(s, noon, sam)
	if !strings.Contains(text, "Waiting for 20s, position 1 of 1 for now.\n  Expected start: not known.\n") {
		t.Errorf("status explains what it does not know:\n%s", text)
	}
	top := uncoded(strings.Join(screen(s, nil, noon, 80, 24, pen{}), "\n"))
	if strings.Contains(top, "First in line") || !strings.Contains(top, "cargo test") {
		t.Errorf("the dashboard explains what it does not know:\n%s", top)
	}
}
