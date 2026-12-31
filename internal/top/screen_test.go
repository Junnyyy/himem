package top

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

func TestScreens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
	}{
		{"typical", 80, 24}, {"typical", 120, 30}, {"typical", 240, 40}, {"typical", 40, 12}, {"typical", 20, 5},
		{"empty", 80, 24}, {"quiet", 80, 24}, {"asleep", 80, 24}, {"stopped", 80, 24},
		{"first-run", 100, 24}, {"turns", 100, 24}, {"crowded", 80, 24}, {"crowded", 120, 50}, {"names", 110, 24},
	} {
		s := example(t, c.name)
		lines := screen(view{State: s}, nil, noon, c.w, c.h, pen{home: sam.home, sessions: sessions{}.meet(s.Jobs)})
		name := fmt.Sprintf("top-%s-%dx%d", c.name, c.w, c.h)
		golden(t, name+".txt", uncoded(strings.Join(lines, "\n"))+"\n")
		if *ansi != "" {
			colour := screen(view{State: s}, nil, noon, c.w, c.h, pen{colour: true, home: sam.home, sessions: sessions{}.meet(s.Jobs)})
			if err := os.WriteFile(filepath.Join(*ansi, name+".ansi"), []byte(strings.Join(colour, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

var code = regexp.MustCompile("\x1b\\[[0-9;]*m")

func uncoded(s string) string { return code.ReplaceAllString(s, "") }

func TestSessionsKeepTheirLetters(t *testing.T) {
	jobs := func(names ...string) (all []state.Job) {
		for _, name := range names {
			all = append(all, state.Job{Job: sched.Job{Session: name}})
		}
		return all
	}
	k := sessions{}.meet(jobs("one", "", "two", "one"))
	k = k.meet(jobs("two"))
	k = k.meet(jobs("three", "one"))
	if want := (sessions{"one", "two", "three"}); k != want {
		t.Errorf("%q, want %q", k, want)
	}
	for i := range 23 {
		k = k.meet(jobs(fmt.Sprint(i)))
	}
	if k = k.meet(jobs("one", "late")); k[0] != "one" || k[1] != "late" {
		t.Errorf("with every letter used, a new session got none or an active one's: %q", k)
	}

	crowd := make([]string, 30)
	for i := range crowd {
		crowd[i] = fmt.Sprint("crowd ", i)
	}
	sessions{}.meet(jobs(crowd...)) // more than there are letters

	s := example(t, "typical")
	for i := range s.Jobs {
		s.Jobs[i].Session = "one"
	}
	if top := strings.Join(screen(view{State: s}, nil, noon, 80, 24, pen{sessions: sessions{"one"}}), "\n"); strings.Contains(top, "A Claude") {
		t.Errorf("a letter for the only session:\n%s", top)
	}
}

func TestEveryWindowSize(t *testing.T) {
	states := map[string]state.State{"absurd": example(t, "typical")}
	for name := range examples.All(noon) {
		states[name] = example(t, name)
	}
	absurd := states["absurd"]
	absurd.Machine.Free, absurd.ForAgents = 1<<60, -1<<60
	absurd.Jobs[0].Cores, absurd.Jobs[0].Footprint, absurd.Jobs[1].Footprint = -1e300, -1<<60, 1<<60

	for name, s := range states {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for w := range 150 {
				for _, h := range []int{0, 1, 2, 5, 9, 17, 18, 19, 25, 39} {
					colour := screen(view{State: s}, nil, noon, w, h, pen{colour: true})
					bare := screen(view{State: s}, nil, noon, w, h, pen{})
					if len(bare) != h {
						t.Fatalf("%s at %dx%d has %d lines", name, w, h, len(bare))
					}
					for i, line := range bare {
						if line != "" && width(line) >= w {
							t.Fatalf("%s at %dx%d: line %d fills %d columns: %q", name, w, h, i, width(line), line)
						}
						if uncoded(colour[i]) != uncoded(line) {
							t.Fatalf("%s at %dx%d: colour changes the text of line %d", name, w, h, i)
						}
						if strings.Contains(line, "\x1b[3") || strings.Contains(line, ";3") {
							t.Fatalf("%s: colour without permission in %q", name, line)
						}
					}
				}
			}
		})
	}
}

// Every command is on the screen or in a count, however small the window.
func TestSmallWindowsCountWhatTheyHide(t *testing.T) {
	s := example(t, "typical")
	for h := 11; h < 24; h++ {
		text := uncoded(strings.Join(screen(view{State: s}, nil, noon, 40, h, pen{}), "\n"))
		if !strings.Contains(text, "cargo test") && !strings.Contains(text, "Waiting  2 commands") && !strings.Contains(text, "and 1 more") {
			t.Errorf("40x%d hides a waiting command:\n%s", h, text)
		}
	}
}

// Footprints count compressed memory at full size, so together they can exceed the memory in use.
func TestLegendShowsWhatWasMeasured(t *testing.T) {
	s := example(t, "typical")
	s.Machine.Free, s.ForAgents = 4*sched.GiB, sched.Room(sched.Snapshot{Machine: sched.Machine{CPUs: 10, RAM: 16 * sched.GiB, Free: sched.GiB}})
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Footprint = 14 * sched.GiB
	text := uncoded(strings.Join(screen(view{State: s}, nil, noon, 100, 24, pen{}), "\n"))
	if want := "apps and macOS    -   █ agents now 14.0   ▒ agents soon  3.0   · left  1.0"; !strings.Contains(text, want) {
		t.Errorf("no %q in\n%s", want, text)
	}
}
