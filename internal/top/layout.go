package top

import "strings"

// The lines of a window are dealt out in rounds. What the Mac holds comes first, then what runs
// and waits, then the last few that ended. What is left goes to the past.
const (
	theMac = iota
	runsAndWaits
	lastEnded
	thePast
	rounds
)

// A section is part of the screen. want is the number of lines that it can use by each round, and
// it takes no fewer than least.
type section struct {
	want  [rounds]int
	least int
	draw  func(n int) []string
}

// from wants n lines in one round and in those after it.
func from(round, n int) (want [rounds]int) {
	for ; round < rounds; round++ {
		want[round] = n
	}
	return want
}

// stack deals h lines out one at a time, so that no section of a round starves another. gap lines
// go above each section but the first.
func stack(h, gap int, sections []section) []string {
	got := make([]int, len(sections))
	deal := func(i, n int) bool {
		cost := n
		if got[i] == 0 && i > 0 {
			cost += gap
		}
		if cost > h {
			return false
		}
		got[i], h = got[i]+n, h-cost
		return true
	}
	for round := range rounds {
		for dealt := true; dealt; {
			dealt = false
			for i, s := range sections {
				switch {
				case got[i] >= s.want[round]:
				case got[i] == 0:
					dealt = deal(i, s.least) || dealt
				default:
					dealt = deal(i, 1) || dealt
				}
			}
		}
	}
	var lines []string
	for i, s := range sections {
		if s.want[thePast] == 0 || got[i] == 0 && !deal(i, s.least) {
			continue
		}
		part := s.draw(got[i] + h)
		h += got[i] - len(part) // the next section can use what this one did not
		if i > 0 {
			lines = append(lines, make([]string, gap)...)
		}
		lines = append(lines, part...)
	}
	return lines
}

// beside joins two columns of the screen.
func beside(a, b []string, w int) []string {
	lines := make([]string, max(len(a), len(b)))
	for i := range lines {
		if i < len(a) {
			lines[i] = a[i]
		}
		if i < len(b) {
			lines[i] = left(lines[i], w+between) + b[i]
		}
	}
	return lines
}

// ledger is the grid of everything that has a scale. The first column holds a time, as it does in
// the tables. cores is zero when the window has no place for a second scale beside the first.
type ledger struct{ time, memory, cores int }

func ledgerOf(w int) (l ledger) {
	if w >= 36 {
		l.time = timeWidth + 2
	}
	l.memory = max(0, w-l.time)
	if w >= 74 {
		l.cores = max(len("agents use 10.0 of 10 cores"), l.memory*3/10)
		l.memory -= l.cores + 3
	}
	return l
}

func (l ledger) line(label, memory, cores string) string {
	if l.time > 0 {
		label = left(right(label, timeWidth), l.time)
	} else {
		label = ""
	}
	if l.cores == 0 {
		return label + memory
	}
	return label + left(memory, l.memory+3) + cores
}

func bar(part float64, n int, glyph string, style func(string) string, k pen) string {
	full := scale(part, n)
	return style(strings.Repeat(glyph, full)) + k.dim(strings.Repeat("·", n-full))
}
