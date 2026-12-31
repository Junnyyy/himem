package top

import "strings"

type round int

const (
	theMac round = iota
	runsAndWaits
	lastEnded
	thePast
	rounds
)

type section struct {
	linesByRound [rounds]int
	leastOrNone  int
	draw         func(n int) []string
}

func linesFrom(first round, n int) (lines [rounds]int) {
	for r := first; r < rounds; r++ {
		lines[r] = n
	}
	return lines
}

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
	for r := range rounds {
		for dealt := true; dealt; {
			dealt = false
			for i, s := range sections {
				switch {
				case got[i] >= s.linesByRound[r]:
				case got[i] == 0:
					dealt = deal(i, s.leastOrNone) || dealt
				default:
					dealt = deal(i, 1) || dealt
				}
			}
		}
	}
	var lines []string
	for i, s := range sections {
		if s.linesByRound[thePast] == 0 || got[i] == 0 && !deal(i, s.leastOrNone) {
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

type scaleColumns struct{ time, memory, cores int }

func scaleColumnsOf(w int) (l scaleColumns) {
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

func (l scaleColumns) line(label, memory, cores string) string {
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
