package top

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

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
		lines := screen(example(t, c.name), nil, noon, c.w, c.h, pen{home: sam.home})
		golden(t, fmt.Sprintf("top-%s-%dx%d.txt", c.name, c.w, c.h), uncoded(strings.Join(lines, "\n"))+"\n")
	}
}

var code = regexp.MustCompile("\x1b\\[[0-9;]*m")

func uncoded(s string) string { return code.ReplaceAllString(s, "") }

func TestEveryWindowSize(t *testing.T) {
	states := map[string]state.State{"absurd": example(t, "typical")}
	for name := range examples.All(noon) {
		states[name] = example(t, name)
	}
	absurd := states["absurd"]
	absurd.Machine.Free, absurd.ForAgents = 1<<60, -1<<60
	absurd.Jobs[0].Cores, absurd.Jobs[0].Footprint, absurd.Jobs[1].Footprint = -1e300, -1<<60, 1<<60

	for name, s := range states {
		for w := range 150 {
			for _, h := range []int{0, 1, 2, 5, 9, 17, 18, 19, 25, 39} {
				colour := screen(s, nil, noon, w, h, pen{colour: true})
				bare := screen(s, nil, noon, w, h, pen{})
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
	}
}
