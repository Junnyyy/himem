package top

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const (
	tick       = 15 * time.Second // one row of dots, of which a line has four
	holds      = 35 * time.Second // the daemon samples every 30 s while all jobs rest, and a write can be late
	remembered = time.Hour
)

type sample struct {
	at           time.Time
	agents, apps sched.Bytes
	cores        float64
}

// sampleOf splits the memory in use. Footprints count compressed memory at full size, so they can
// exceed what is in use. The part of the apps is then below zero, and not known.
func sampleOf(s state.State) sample {
	now := sample{at: s.Updated}
	for _, j := range s.Jobs {
		if !j.Waiting() {
			now.agents += j.Footprint
			now.cores += j.Cores
		}
	}
	now.apps = s.Machine.RAM - free(s.Machine) - now.agents
	return now
}

func free(m sched.Machine) sched.Bytes { return min(max(0, m.Free), m.RAM) }

// trend holds what the dashboard read since it was opened, oldest first, one sample for each tick.
type trend []sample

func (t trend) with(s sample) trend {
	if n := len(t); n > 0 {
		switch last := t[n-1].at; {
		case s.at.Before(last): // the clock was set back
			t = nil
		case s.at.Truncate(tick).Equal(last.Truncate(tick)):
			t = t[:n-1]
		}
	}
	t = slices.DeleteFunc(t, func(old sample) bool { return s.at.Sub(old.at) > remembered })
	return append(t, s)
}

// ticks gives the last n ticks, newest first. One that himem did not see has no time.
func (t trend) ticks(n int) []sample {
	seen := make([]sample, n)
	if len(t) == 0 {
		return seen
	}
	at := t[len(t)-1].at.Truncate(tick)
	for i := range seen {
		for len(t) > 0 && t[len(t)-1].at.Truncate(tick).After(at) {
			t = t[:len(t)-1]
		}
		if len(t) > 0 && at.Sub(t[len(t)-1].at) <= holds {
			seen[i] = t[len(t)-1]
		}
		at = at.Add(-tick)
	}
	return seen
}

// band is one amount on a scale: apps from zero, and agents from there to all. Both are parts of
// the full width.
type band struct{ apps, all float64 }

const blank = '\u2800' // the first of the Braille patterns, where each dot is one bit

var dots = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// graph draws four ticks in w columns, the newest on top. Apps get every other dot, which tells
// them from agents without colour. A tick that himem saw has a dot even at zero.
func graph(ticks []sample, w int, of func(sample) band, k pen) string {
	line, run, solid := "", "", false
	end := func() {
		style := k.apps
		if solid {
			style = k.agents
		}
		if run != "" {
			line += style(run)
		}
		run = ""
	}
	for x := range w {
		cell, agents := ' ', false
		for down, s := range ticks {
			if s.at.IsZero() {
				continue
			}
			b := of(s)
			apps, all := scale(b.apps, 2*w), max(1, scale(b.all, 2*w))
			for side, dot := range dots[down] {
				at := 2*x + side
				if at < all && (at >= apps || (at+down)%2 == 0) {
					cell = max(cell, blank) | dot
					agents = agents || at >= apps
				}
			}
		}
		if agents != solid && cell != ' ' {
			end()
			solid = agents
		}
		run += string(cell)
	}
	run = strings.TrimRight(run, " ")
	end()
	return line
}

func scale(part float64, n int) int {
	return int(math.Round(min(1, max(0, part)) * float64(n)))
}

func share(part, whole sched.Bytes) float64 { return float64(part) / float64(whole) }
