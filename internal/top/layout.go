package top

import "strings"

// The rounds in which stack deals out lines, in order.
const (
	theMac = iota
	runsAndWaits
	lastEnded
	thePast
	rounds
)

// want counts the lines that a section can use by each round. It gets at least least, or none.
type section struct {
	want  [rounds]int
	least int
	draw  func(n int) []string
}

func wantFrom(round, n int) (want [rounds]int) {
	for ; round < rounds; round++ {
		want[round] = n
	}
	return want
}

// stack deals the lines out one at a time, so that no section of a round starves another.
func stack(spare, gap int, sections []section) []string {
	got := make([]int, len(sections))
	deal := func(i, n int) bool {
		cost := n
		if got[i] == 0 && i > 0 {
			cost += gap
		}
		if cost > spare {
			return false
		}
		got[i], spare = got[i]+n, spare-cost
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
		part := s.draw(got[i] + spare)
		spare += got[i] - len(part)
		if i > 0 {
			lines = append(lines, make([]string, gap)...)
		}
		lines = append(lines, part...)
	}
	return lines
}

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

// ledger is the widths of the columns of everything that has a scale. One that does not fit is zero.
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
