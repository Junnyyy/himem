package top

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

func TestDashboardWritesOnlyWhatChanged(t *testing.T) {
	now := time.Now()
	s := examples.All(now)["typical"]
	dir := himemDir(t, encode(t, s))
	d := dashboard{dir: dir}
	if first := d.frame(now, 80, 24); strings.Count(first, "\x1b[K") != 24 {
		t.Errorf("the first frame is not whole: %q", first)
	}
	if again := d.frame(now, 80, 24); again != "" {
		t.Errorf("nothing changed, and yet: %q", again)
	}
	// Three running, two waiting, and the one that ended seconds ago have a clock.
	if tick := d.frame(now.Add(time.Second), 80, 24); strings.Count(tick, "\x1b[K") != 6 {
		t.Errorf("one second later: %q", tick)
	}
	if resized := d.frame(now.Add(time.Second), 100, 30); strings.Count(resized, "\x1b[K") != 30 {
		t.Errorf("a new size is not drawn whole: %q", resized)
	}

	// Trouble with the file shows at once, and so does the end of it.
	for _, c := range []struct {
		data []byte
		want string
	}{{[]byte("{"), "damaged"}, {[]byte(`{"Version":9}`), "newer himem"}, {encode(t, s), "cargo build"}} {
		if err := os.WriteFile(filepath.Join(dir, "state.json"), c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if frame := d.frame(now, 100, 30); !strings.Contains(frame, c.want) {
			t.Errorf("no %q in %q", c.want, frame)
		}
	}
	if err := os.Remove(filepath.Join(dir, "state.json")); err != nil {
		t.Fatal(err)
	}
	if frame := d.frame(now, 100, 30); !strings.Contains(frame, "has not scheduled a command yet") {
		t.Errorf("without a file: %q", frame)
	}
}

// An old state may name processes that ended, and whose numbers now belong to others.
func TestStaleStateKeepsOnlyLiveProcesses(t *testing.T) {
	me, err := mac.ReadUsage(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s := examples.All(now.Add(-12 * time.Minute))["typical"]
	s.Jobs = s.Jobs[:3]
	s.Jobs[0].Command, s.Jobs[0].PID, s.Jobs[0].ProcessStart = "live", me.PID, me.Start
	s.Jobs[1].Command, s.Jobs[1].PID, s.Jobs[1].ProcessStart = "reused", me.PID, me.Start-1
	s.Jobs[2].Command, s.Jobs[2].PID = "gone", 99999999
	dir := himemDir(t, encode(t, s))

	var out strings.Builder
	if err := Status(&out, dir, false); err != nil {
		t.Fatal(err)
	}
	d := dashboard{dir: dir}
	d.frame(now, 80, 24)
	for name, text := range map[string]string{"status": out.String(), "top": strings.Join(d.lines, "\n")} {
		if !strings.Contains(text, "looked 12m ago") || !strings.Contains(text, "live") {
			t.Errorf("%s hides the age or the live job:\n%s", name, text)
		}
		if !strings.Contains(text, "The processes of 2 more commands have ended since") {
			t.Errorf("%s hides the commands whose process ended:\n%s", name, text)
		}
		for _, wrong := range []string{"reused", "gone", "Making progress", "Mac is fine", "room for", "Idle"} {
			if strings.Contains(text, wrong) {
				t.Errorf("%s presents an old state as current with %q:\n%s", name, wrong, text)
			}
		}
	}
}
