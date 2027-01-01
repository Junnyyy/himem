package top

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

func TestScreens(t *testing.T) {
	type size struct{ w, h int }
	for _, c := range []struct {
		name    string
		helping bool
		sizes   []size
	}{
		{"typical", false, []size{{20, 5}, {40, 12}, {60, 20}, {80, 24}, {120, 40}}},
		{"crowded", false, []size{{40, 12}, {80, 24}, {120, 50}}},
		{"first-run", false, []size{{80, 24}}},
		{"turns", false, []size{{100, 24}}},
		{"names", false, []size{{110, 24}}},
		{"quiet", false, []size{{80, 24}}},
		{"empty", false, []size{{80, 24}}},
		{"asleep", false, []size{{80, 24}}},
		{"stopped", false, []size{{80, 24}}},
		{"typical", true, []size{{40, 24}, {80, 24}}},
	} {
		s := example(t, c.name)
		for _, at := range c.sizes {
			draw := func(colour bool) string {
				return strings.Join(screen(view{State: s, apps: someApps}, nil, noon, at.w, at.h, c.helping, pen{colour: colour, home: sam.home}), "\n") + "\n"
			}
			name := fmt.Sprintf("top-%s-%dx%d", c.name, at.w, at.h)
			if c.helping {
				name = fmt.Sprintf("help-%dx%d", at.w, at.h)
			}
			golden(t, name+".txt", uncoded(draw(false)))
			if *ansi != "" {
				if err := os.WriteFile(filepath.Join(*ansi, name+".ansi"), []byte(draw(true)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

var code = regexp.MustCompile("\x1b\\[[0-9;]*m")

func uncoded(s string) string { return code.ReplaceAllString(s, "") }

func shown(s state.State, w, h int) string {
	return uncoded(strings.Join(screen(view{State: s, apps: someApps}, nil, noon, w, h, false, pen{}), "\n"))
}

func widthStep() int {
	if testing.Short() {
		return 7
	}
	return 1
}

func TestEveryWindowSize(t *testing.T) {
	t.Parallel()
	states := map[string]state.State{"absurd": example(t, "typical")}
	for name := range examples.All(noon) {
		states[name] = example(t, name)
	}
	absurd := states["absurd"]
	absurd.Machine.Free, absurd.ForAgents = 1<<60, -1<<60
	absurd.Jobs[0].Cores, absurd.Jobs[0].Footprint, absurd.Jobs[1].Footprint = -1e300, -1<<60, 1<<60

	check := func(name string, s state.State, helping bool) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for w := 0; w < 130; w += widthStep() {
				for h := range 40 {
					colour := screen(view{State: s, apps: someApps}, nil, noon, w, h, helping, pen{colour: true})
					bare := screen(view{State: s, apps: someApps}, nil, noon, w, h, helping, pen{})
					if len(bare) != h || len(colour) != h {
						t.Fatalf("%s at %dx%d has %d lines without colour and %d with it", name, w, h, len(bare), len(colour))
					}
					for i, line := range bare {
						if line != "" && width(line) >= w {
							t.Fatalf("%s at %dx%d: line %d fills %d columns: %q", name, w, h, i, width(line), line)
						}
						if colour[i] != line && uncoded(colour[i]) != uncoded(line) {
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
	check("help", state.State{}, true)
	for name, s := range states {
		check(name, s, false)
	}
}

func TestNoCommandIsHiddenWithoutACount(t *testing.T) {
	t.Parallel()
	counts := regexp.MustCompile(`and (\d+) more|(?:Running|Waiting)  (\d+)|(\d+) running, (\d+) waiting`)
	for _, name := range []string{"typical", "crowded", "turns", "first-run"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := example(t, name)
			for i := range s.Jobs {
				s.Jobs[i].Command = fmt.Sprintf("job%02d", i)
			}
			for w := 30; w < 130; w += widthStep() {
				for h := 2; h < 50; h++ {
					text := shown(s, w, h)
					total := strings.Count(text, "job")
					for _, match := range counts.FindAllStringSubmatch(text, -1) {
						for _, digits := range match[1:] {
							n := 0
							_, _ = fmt.Sscan(digits, &n)
							total += n
						}
					}
					if total != len(s.Jobs) {
						t.Fatalf("%s at %dx%d accounts for %d of %d commands:\n%s", name, w, h, total, len(s.Jobs), text)
					}
				}
			}
		})
	}
}

func TestMemoryBarHasNoFreePartWithoutFreeMemory(t *testing.T) {
	for name, free := range map[string]bool{"typical": true, "crowded": false, "first-run": false} {
		if bar := memoryBar(example(t, name), 80, pen{})[0]; strings.Contains(bar, "·") != free {
			t.Errorf("%s: free memory in the bar should be %v: %s", name, free, bar)
		}
	}
}

func TestMemoryBarSaysWhoHoldsIt(t *testing.T) {
	s := example(t, "typical")
	if text := shown(s, 80, 24); !strings.Contains(text, "▓ apps  7.7   █ agents  3.0   ▒ reserved  2.6   · free  2.7 GB") {
		t.Errorf("wrong amounts in\n%s", text)
	}

	compressed := s
	compressed.Jobs = s.Jobs[:1]
	compressed.Jobs[0].Footprint = 18 * sched.GiB
	if text := shown(compressed, 80, 24); !strings.Contains(text, "▓ apps    ?   █ agents 18.0") {
		t.Errorf("an amount that himem cannot know in\n%s", text)
	}
}

func TestStatusOfARunningCommand(t *testing.T) {
	s := example(t, "typical")
	j := &s.Jobs[1]
	for _, c := range []struct {
		usual time.Duration
		want  string
	}{{0, "working"}, {130 * time.Second, "working, <1m left"}, {5 * time.Minute, "working, ~3m left"}, {time.Minute, "working, longer than usual"}} {
		j.Estimate.Duration = c.usual
		if got := uncoded(doing(*j, s.Updated, noon, false, pen{})); got != c.want {
			t.Errorf("usual time %v: %q, want %q", c.usual, got, c.want)
		}
	}
}

func TestEveryReasonHasWords(t *testing.T) {
	for _, reason := range sched.Reasons {
		j := state.Job{Decision: sched.Decision{Reason: reason, Position: 1, Wait: 10 * time.Minute}}
		if text := waitsFor(j, noon, noon, false, pen{}); text != "starts in ~10m" {
			t.Errorf("%s: %q does not say when", reason, text)
		}
		j.Decision.Wait = 0
		for _, w := range []int{40, 80} {
			text := uncoded(waitsFor(j, noon, noon, w < phrasesFrom, pen{}))
			if _, waits := reasons[reason]; waits && width(text) > columnsOf(w).status {
				t.Errorf("%s: %q does not fit at width %d", reason, text, w)
			}
		}
	}
}

func TestKeys(t *testing.T) {
	for _, c := range []struct {
		keys                string
		helping, help, quit bool
	}{
		{"?", false, true, false}, {"?", true, false, false}, {"h", false, true, false},
		{"\x1b", true, false, false}, {"\x1b", false, false, false},
		{"\x1b[A", true, true, false}, {"\x1b[200~q", false, false, false},
		{"q", false, false, true}, {"q", true, true, true}, {"\x03", false, false, true}, {"x", false, false, false},
	} {
		if help, quit := press([]byte(c.keys), c.helping); help != c.help || quit != c.quit {
			t.Errorf("%q with help %v: help %v, quit %v", c.keys, c.helping, help, quit)
		}
	}
}

func TestColoursKeepTheirMeaning(t *testing.T) {
	const red, green, yellow, cyan = "\x1b[1;31m", "\x1b[32m", "\x1b[33m", "\x1b[36m"
	draw := func(name string) string {
		return strings.Join(screen(view{State: example(t, name)}, nil, noon, 80, 24, false, pen{colour: true}), "\n")
	}
	text := draw("typical")
	for _, want := range []string{green + "●", green + "working", yellow + "slowed", cyan + "█"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(text, red) {
		t.Errorf("nothing is wrong here, and yet:\n%q", text)
	}
	if text := draw("first-run"); !strings.Contains(text, red+"▲") {
		t.Errorf("trouble without red:\n%q", text)
	}
}
