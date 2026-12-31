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
	tick        = 15 * time.Second
	writeDelay  = 5 * time.Second
	sampleLasts = state.SampledAtRest + writeDelay
	remembered  = time.Hour

	ticksPerLine = 4 // a Braille pattern has four rows of dots
)

type sample struct {
	at           time.Time
	agents, apps sched.Bytes
	cores        float64
}

func (s sample) seen() bool { return !s.at.IsZero() }

func (s sample) appsKnown() bool { return s.apps >= 0 }

// macOS counts compressed memory in a footprint at full size, so footprints can exceed the memory in use.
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

type trend []sample

func (t trend) with(s sample) trend {
	if n := len(t); n > 0 {
		last := t[n-1].at
		clockSetBack, sameTick := s.at.Before(last), s.at.Truncate(tick).Equal(last.Truncate(tick))
		switch {
		case clockSetBack:
			t = nil
		case sameTick:
			t = t[:n-1]
		}
	}
	t = slices.DeleteFunc(t, func(old sample) bool { return s.at.Sub(old.at) > remembered })
	return append(t, s)
}

func (t trend) newestFirst(n int) []sample {
	seen := make([]sample, n)
	if len(t) == 0 {
		return seen
	}
	at := t[len(t)-1].at.Truncate(tick)
	for i := range seen {
		for len(t) > 0 && t[len(t)-1].at.Truncate(tick).After(at) {
			t = t[:len(t)-1]
		}
		if len(t) > 0 && at.Sub(t[len(t)-1].at) <= sampleLasts {
			seen[i] = t[len(t)-1]
		}
		at = at.Add(-tick)
	}
	return seen
}

type band struct{ appsEnd, agentsEnd float64 }

const blank = '\u2800' // the first of the Braille patterns, where each dot is one bit

var dots = [ticksPerLine][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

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
			if !s.seen() {
				continue
			}
			b := of(s)
			apps, all := scale(b.appsEnd, 2*w), max(1, scale(b.agentsEnd, 2*w))
			for side, dot := range dots[down] {
				at := 2*x + side
				ofAgents, everyOther, onlyDot := at >= apps, (at+down)%2 == 0, all == 1
				if at < all && (ofAgents || everyOther || onlyDot) {
					cell = max(cell, blank) | dot
					agents = agents || ofAgents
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
