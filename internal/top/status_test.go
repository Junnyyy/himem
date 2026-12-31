package top

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"unicode"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
	"github.com/Junnyyy/himem/internal/words"
)

func TestStatus(t *testing.T) {
	for name := range examples.All(noon) {
		text := status(view{State: example(t, name)}, noon, sam)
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
	if phrase := words.Denial.FindString(text); phrase != "" {
		t.Errorf("%s holds %q", name, phrase)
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

func TestExpectedStart(t *testing.T) {
	predicted, unknown := state.Job{Decision: sched.Decision{Wait: 98 * time.Second}}, state.Job{}
	for _, c := range []struct {
		job  state.Job
		age  time.Duration
		want string
	}{
		{predicted, 0, "in about 1m40s."},
		{predicted, 30 * time.Second, "in about 1m10s."},
		{predicted, 98 * time.Second, "not known. The last estimate has passed."},
		{unknown, 0, "not known yet."},
	} {
		if got := start(c.job, noon, noon.Add(c.age)); got != c.want {
			t.Errorf("after %v: %q, want %q", c.age, got, c.want)
		}
	}
}

// A newer daemon can send a reason that this version does not know. It must not get a cause.
func TestUnknownReason(t *testing.T) {
	s := example(t, "typical")
	s.Jobs = s.Jobs[len(s.Jobs)-1:]
	s.Jobs[0].Decision = sched.Decision{Reason: "new", Position: 1}
	text := status(view{State: s}, noon, sam)
	if !strings.Contains(text, "Waiting for 20s, position 1 of 1 for now.\n  Expected start: not known yet.\n") {
		t.Errorf("status explains what it does not know:\n%s", text)
	}
	top := uncoded(strings.Join(screen(view{State: s}, nil, nil, noon, 80, 24, pen{}), "\n"))
	if strings.Contains(top, "First in line") || !strings.Contains(top, "cargo test") {
		t.Errorf("the dashboard explains what it does not know:\n%s", top)
	}
}

// A folder can have any name. The text must stay harmless, and JSON must keep the name.
func TestFolderNamesThatMislead(t *testing.T) {
	s := example(t, "typical")
	for _, folder := range []string{
		"/tmp/sandbox", "/tmp/a\r" + "ead-only file system", "/tmp/Permission Denied", "/tmp/a\u009b2J", "/tmp/\u202eabc", "/tmp/\U000e0001",
	} {
		s.Jobs[0].Folder, s.Recent[0].Folder = folder, folder
		page(t, folder, status(view{State: s}, noon, sam))
		page(t, folder, uncoded(strings.Join(screen(view{State: s}, nil, nil, noon, 79, 40, pen{}), "\n")))
		var b strings.Builder
		if err := writeJSON(&b, s, noon); err != nil {
			t.Fatal(err)
		}
		for _, r := range b.String() {
			if r != '\n' && !unicode.IsGraphic(r) {
				t.Errorf("%q: JSON holds %U", folder, r)
			}
		}
		if phrase := words.Denial.FindString(b.String()); phrase != "" {
			t.Errorf("%q: JSON holds %q", folder, phrase)
		}
		var d document
		if err := json.Unmarshal([]byte(b.String()), &d); err != nil || d.Running[0].Folder != folder {
			t.Errorf("%q reads back as %q, %v", folder, d.Running[0].Folder, err)
		}
	}
}

func TestOwnFolderIsFoundWhateverItsName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev-👩\u200d💻")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	dir, err := unix.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", "/somewhere/else")
	s := examples.All(time.Now())["crowded"]
	s.Jobs[20].Command, s.Jobs[20].Folder = "cargo test own", dir
	var out strings.Builder
	if err := Status(&out, himemDir(t, encode(t, s)), false); err != nil || !strings.Contains(out.String(), "`cargo test own` in this folder") {
		t.Errorf("%v\n%s", err, &out)
	}
}

func TestStaleJSONKeepsWhatWasLastSeen(t *testing.T) {
	var out strings.Builder
	if err := Status(&out, himemDir(t, encode(t, examples.All(time.Now())["stopped"])), true); err != nil {
		t.Fatal(err)
	}
	var d document
	if err := json.Unmarshal([]byte(out.String()), &d); err != nil || d.Current || len(d.Waiting) != 2 || len(d.Running) != 3 {
		t.Errorf("%v\n%s", err, &out)
	}
}

func TestAlmostEnoughRoomShowsTheDifference(t *testing.T) {
	s := example(t, "typical")
	s.ForAgents = s.Jobs[3].Estimate.Memory - 32*sched.MiB
	if text := status(view{State: s}, noon, sam); !strings.Contains(strings.Join(strings.Fields(text), " "), "need 3481 MB, and there is room for 3449 MB") {
		t.Error(text)
	}
}
