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
		{"typical", 20, 5}, {"typical", 40, 12}, {"typical", 60, 20}, {"typical", 80, 24}, {"typical", 100, 30}, {"typical", 120, 40},
		{"typical", 200, 50}, {"typical", 240, 70}, {"typical", 200, 12}, {"typical", 50, 60},
		{"empty", 80, 24}, {"quiet", 80, 24}, {"asleep", 80, 24}, {"stopped", 80, 24},
		{"first-run", 100, 24}, {"turns", 100, 24}, {"crowded", 80, 24}, {"crowded", 120, 50}, {"crowded", 200, 50}, {"quiet", 120, 40}, {"names", 110, 24},
	} {
		s := example(t, c.name)
		past := trendOf(append(examples.Before(s, 45), s)...)
		lines := screen(view{State: s}, past, nil, noon, c.w, c.h, pen{home: sam.home, sessions: sessions{}.meet(s.Jobs)})
		name := fmt.Sprintf("top-%s-%dx%d", c.name, c.w, c.h)
		golden(t, name+".txt", uncoded(strings.Join(lines, "\n"))+"\n")
		if *ansi != "" {
			colour := screen(view{State: s}, past, nil, noon, c.w, c.h, pen{colour: true, home: sam.home, sessions: sessions{}.meet(s.Jobs)})
			if err := os.WriteFile(filepath.Join(*ansi, name+".ansi"), []byte(strings.Join(colour, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func trendOf(states ...state.State) (past trend) {
	for _, s := range states {
		past = past.with(sampleOf(s))
	}
	return past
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
	if top := strings.Join(screen(view{State: s}, nil, nil, noon, 80, 24, pen{sessions: sessions{"one"}}), "\n"); strings.Contains(top, "A Claude") {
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
			past := trendOf(append(examples.Before(s, 45), s)...)
			for w := 0; w < 250; w++ {
				if w > 155 { // one layout from here
					w += 12
				}
				for _, h := range []int{0, 1, 2, 5, 9, 12, 17, 18, 19, 25, 40, 70} {
					colour := screen(view{State: s}, past, nil, noon, w, h, pen{colour: true})
					bare := screen(view{State: s}, past, nil, noon, w, h, pen{})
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
		text := uncoded(strings.Join(screen(view{State: s}, nil, nil, noon, 40, h, pen{}), "\n"))
		if !strings.Contains(text, "cargo test") && !strings.Contains(text, "Waiting  2 commands") && !strings.Contains(text, "and 1 more") {
			t.Errorf("40x%d hides a waiting command:\n%s", h, text)
		}
	}
}

func TestShortWindowsNameEveryCommandBeforeTheRest(t *testing.T) {
	s := example(t, "typical")
	for h := 12; h < 24; h++ {
		text := strings.Join(shown(s, nil, 40, h), "\n")
		for _, want := range []string{"npm run dev", "cargo build", "pytest", "xcodebuild test", "cargo test", "room for 2.7 GB", "4.6 of 10 cores"} {
			if !strings.Contains(text, want) {
				t.Errorf("40x%d hides %q:\n%s", h, want, text)
			}
		}
	}
}

// Footprints count compressed memory at full size, so together they can exceed the memory in use.
func TestLegendShowsWhatWasMeasured(t *testing.T) {
	s := example(t, "typical")
	s.Machine.Free, s.ForAgents = 4*sched.GiB, sched.Room(sched.Snapshot{Machine: sched.Machine{CPUs: 10, RAM: 16 * sched.GiB, Free: sched.GiB}})
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].Footprint = 14 * sched.GiB
	text := uncoded(strings.Join(screen(view{State: s}, nil, nil, noon, 100, 24, pen{}), "\n"))
	if want := "apps and macOS    -  █ agents 14.0  ▒ agents soon  3.0  · left  1.0"; !strings.Contains(text, want) {
		t.Errorf("no %q in\n%s", want, text)
	}
}

func shown(s state.State, past trend, w, h int) []string {
	var lines []string
	for _, line := range screen(view{State: s}, past, nil, noon, w, h, pen{}) {
		lines = append(lines, uncoded(line))
	}
	return lines
}

func lineWith(t *testing.T, lines []string, text string) string {
	t.Helper()
	for _, line := range lines {
		if strings.Contains(line, text) {
			return line
		}
	}
	t.Fatalf("no line with %q in\n%s", text, strings.Join(lines, "\n"))
	return ""
}

// The verdict and the counts are the last to go.
func TestVerdictAndCountsStay(t *testing.T) {
	for name, counts := range map[string]string{"typical": "3 running, 2 waiting", "crowded": "7 running, 24 waiting", "first-run": "1 running, 2 waiting"} {
		s := example(t, name)
		for w := 24; w < 250; w++ {
			for _, h := range []int{2, 5, 12, 24} {
				if text := strings.Join(shown(s, nil, w, h)[:2], "\n"); !strings.Contains(text, counts) || !strings.Contains(text, "The Mac") && !strings.Contains(text, "Memory is short") {
					t.Fatalf("%s at %dx%d begins with\n%s", name, w, h, text)
				}
			}
		}
	}
}

func TestRunningAndWaitingComeBeforeThePast(t *testing.T) {
	s := example(t, "typical")
	past := trendOf(append(examples.Before(s, 45), s)...)
	for _, size := range [][2]int{{80, 24}, {60, 20}, {100, 30}, {200, 12}, {50, 60}, {240, 70}} {
		text := strings.Join(shown(s, past, size[0], size[1]), "\n")
		for _, want := range []string{"npm run dev", "cargo build", "pytest", "xcodebuild test", "cargo test", "First in line"} {
			if !strings.Contains(text, want) {
				t.Errorf("no %q at %v:\n%s", want, size, text)
			}
		}
	}
}

// The line of the next command ends where the memory begins that himem keeps free. Dashes are what
// others hold of the memory that it needs.
func TestNextCommandAgainstTheRoom(t *testing.T) {
	s := example(t, "typical")
	first := &s.Jobs[3]
	for _, c := range []struct {
		needs       float64
		fits, lacks bool
	}{{1, true, false}, {2.6, true, false}, {5, true, true}, {15, true, true}, {40, true, true}} {
		first.Estimate.Memory = sched.Bytes(c.needs * float64(sched.GiB))
		lines := shown(s, nil, 120, 40)
		next, now := []rune(lineWith(t, lines, "   next  ")), []rune(lineWith(t, lines, "    now  "))
		fits, lacks := strings.ContainsRune(string(next), '━'), strings.ContainsRune(string(next), '╍')
		if fits != c.fits || lacks != c.lacks {
			t.Errorf("%.1f GB: fits %v, lacks %v in %q", c.needs, fits, lacks, string(next))
		}
		for i, r := range next {
			if r == '━' && now[i] != '·' || r == '╍' && now[i] == '·' {
				t.Fatalf("%.1f GB: column %d says %q below %q", c.needs, i, r, now[i])
			}
		}
	}

	s.ForAgents = -sched.GiB // everything free is promised
	s.Machine.Free = sched.GiB / 2
	if next := lineWith(t, shown(s, nil, 120, 40), "   next  "); strings.ContainsRune(next, '━') {
		t.Errorf("room that does not exist in %q", next)
	}
}

func TestColoursKeepTheirMeaning(t *testing.T) {
	const red, green, yellow = "\x1b[1;31m", "\x1b[32m", "\x1b[33m"
	s := example(t, "typical")
	s.Recent[3].Exit = 143
	text := strings.Join(screen(view{State: s}, nil, nil, noon, 120, 40, pen{colour: true}), "\n")
	for _, want := range []string{green + "●", green + "working", yellow + "slow", yellow + "agents", green + "exit 0", red + "exit 101"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Count(text, red) != 1 {
		t.Errorf("only a failed command is wrong here, and yet:\n%q", text)
	}
}
