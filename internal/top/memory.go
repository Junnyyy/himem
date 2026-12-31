package top

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func holdings(s state.State, queue []state.Job, w int, short bool, k pen) section {
	l, now := scaleColumnsOf(w), sampleOf(s)
	soon := expected(s)

	total, room := gb(s.Machine.RAM)+" GB", k.dim("·")+" room for "+k.bold(gb(max(0, s.ForAgents)))+" GB"
	title := k.bold("Memory")
	used, most := usedCores(now.cores, s.Machine.CPUs), width(usedCores(float64(s.Machine.CPUs), s.Machine.CPUs))
	if most+width("agents use ") <= max(l.cores, l.memory-22) {
		most += width("agents use ")
		used = "agents use " + used
	}
	cores := func(n int) string { return bar(now.cores/float64(s.Machine.CPUs), n, "█", k.agents, k) }

	var rows []row
	leftFrom := 0
	oneLine := short && l.cores == 0 && l.time > 0
	if oneLine {
		if l.memory >= 46 {
			room += k.dim(" of " + total)
		}
		strip, _ := memoryStrip(s, now, soon, l.memory-width(room)-2, k)
		rows = append(rows, row{stripRow, l.line(title, strip+"  "+room, "")})
	} else {
		size := k.dim(total)
		if l.time == 0 {
			size = title + "  " + size
		}
		strip, end := memoryStrip(s, now, soon, l.memory, k)
		leftFrom = end
		rows = append(rows, row{titleRow, l.line(title, ends(size, room+" more", l.memory), k.bold(used))}, row{stripRow, l.line(k.bold("now"), strip, cores(l.cores))})
	}
	if !oneLine && len(queue) > 0 {
		rows = append(rows, row{nextRow, l.line("next", need(s, queue[0], leftFrom, l.memory, k), "")})
	}
	for _, text := range legend(s, now, soon, w-l.time, k) {
		rows = append(rows, row{legendRow, l.line("", text, "")})
	}
	if l.cores == 0 {
		text := used
		if n := min(40, l.memory-most-2); l.time == 0 {
			text = "Cores  " + used
		} else if n >= 5 {
			text = cores(n) + "  " + used
		}
		rows = append(rows, row{coresRow, l.line(k.bold("Cores"), text, "")})
	}
	lines := linesFrom(theMac, len(rows))
	if short {
		for round := range thePast {
			lines[round] = figuresBeforeCommands
		}
	}
	return section{linesByRound: lines, leastOrNone: 1, draw: func(n int) []string {
		kept := slices.Clone(rows)
		for least := nextRow; len(kept) > max(1, n); least-- {
			kept = slices.DeleteFunc(kept, func(r row) bool { return r.importance == least })
		}
		var lines []string
		for _, r := range kept {
			lines = append(lines, r.text)
		}
		return lines
	}}
}

type row struct {
	importance importance
	text       string
}

type importance int

const (
	stripRow importance = iota
	titleRow
	coresRow
	legendRow
	nextRow
)

const figuresBeforeCommands = 2

func memoryStrip(s state.State, now sample, soon sched.Bytes, w int, k pen) (strip string, leftFrom int) {
	held := memoryBand(s.Machine.RAM)(now)
	for _, part := range []struct {
		glyph string
		style func(string) string
		end   float64
	}{{"▓", k.apps, held.appsEnd}, {"█", k.agents, held.agentsEnd}, {"▒", k.agents, held.agentsEnd + share(soon, s.Machine.RAM)}} {
		if n := scale(part.end, w) - leftFrom; n > 0 {
			strip += part.style(strings.Repeat(part.glyph, n))
			leftFrom += n
		}
	}
	kept := w - max(leftFrom, keptFrom(s.Machine, w))
	return strip + k.dim(strings.Repeat("·", w-leftFrom-kept)+strings.Repeat("░", kept)), leftFrom
}

func usedCores(cores float64, of int) string { return fmt.Sprintf("%.1f of %d cores", cores, of) }

func keptFrom(m sched.Machine, w int) int { return scale(1-share(m.Floor(), m.RAM), w) }

func need(s state.State, j state.Job, leftFrom, w int, k pen) string {
	needs, kept := " needs "+gb(j.Estimate.Memory)+" GB", s.Machine.Floor()
	if j.Estimate.Memory > s.Machine.RAM-kept {
		needs += ", runs alone"
		return cut(j.Command, w-width(needs)) + needs
	}
	keptStart := keptFrom(s.Machine, w)
	start := max(0, min(scale(1-share(kept+j.Estimate.Memory, s.Machine.RAM), w), keptStart-1))
	lacks := 0
	if j.Estimate.Memory > s.ForAgents {
		const leastVisible = 1
		lacks = min(max(leastVisible, leftFrom-start), keptStart-start)
	}
	fits := keptStart - start - lacks
	before, inside := start-2, max(lacks, fits)-4
	label := j.Command + needs
	if size := " " + gb(j.Estimate.Memory) + " GB"; width(label) > before {
		label = strings.TrimSpace(cut(j.Command, max(before, inside)-width(size)) + size)
	}
	var lead, onLacks, onFits string
	switch {
	case width(label) <= before:
		lead = label
	case width(label) > inside:
	case inside == lacks-4:
		onLacks = label
	default:
		onFits = label
	}
	return left(lead, start) + ruled("╍", lacks, onLacks, k.caution) + ruled("━", fits, onFits, k.agents)
}

func ruled(glyph string, n int, label string, style func(string) string) string {
	if label == "" {
		return style(strings.Repeat(glyph, n))
	}
	return style(glyph) + " " + label + " " + style(strings.Repeat(glyph, n-3-width(label)))
}

func legend(s state.State, now sample, soon sched.Bytes, w int, k pen) []string {
	digits := width(gb(s.Machine.RAM))
	kept := min(s.Machine.Floor(), max(0, free(s.Machine)-soon))
	apps := gb(now.apps)
	if !now.appsKnown() {
		apps = "-"
	}
	parts := func(appsName, soonName string) []string {
		return []string{
			k.apps("▓") + " " + appsName + " " + right(apps, digits), k.agents("█") + " agents " + right(gb(now.agents), digits),
			k.agents("▒") + " " + soonName + " " + right(gb(soon), digits), k.dim("░") + " kept " + right(gb(kept), digits),
		}
	}
	long := parts("apps and macOS", "agents soon")
	if one := strings.Join(long, "  "); width(one) <= w {
		return []string{one}
	}
	first := max(width(long[0]), width(long[2]))
	if first+2+width(long[1]) > w {
		long = parts("apps", "soon")
		first = width(long[0])
	}
	return []string{left(long[0], first) + "  " + long[1], left(long[2], first) + "  " + long[3]}
}

func memoryBand(ram sched.Bytes) func(sample) band {
	return func(s sample) band {
		used := s.apps + s.agents
		return band{appsEnd: share(max(0, s.apps), ram), agentsEnd: share(used, ram)}
	}
}

func coresBand(cpus int) func(sample) band {
	return func(s sample) band { return band{agentsEnd: s.cores / float64(cpus)} }
}

func minutesAgo(n int) string {
	if n == 0 {
		return "<1m ago"
	}
	return fmt.Sprintf("%dm ago", n)
}

const minutesShown = int(remembered / (ticksPerLine * tick))

func earlier(s state.State, past trend, w int, k pen) section {
	l := scaleColumnsOf(w)
	if l.time == 0 {
		return section{}
	}
	return section{linesByRound: linesFrom(thePast, 1+minutesShown), leastOrNone: 3, draw: func(n int) []string {
		n = min(n-1, minutesShown)
		cores := ""
		if l.cores > 0 {
			cores = k.dim("cores")
		}
		lines := []string{l.line(k.bold("Earlier"), k.dim(ends("memory", "since himem top opened", l.memory)), cores)}
		seen := past.newestFirst(ticksPerLine * n)
		for i := range n {
			minute := seen[ticksPerLine*i : ticksPerLine*(i+1)]
			label := ""
			for _, one := range minute {
				if one.seen() {
					label = k.dim(minutesAgo(i))
				}
			}
			cores := graph(minute, l.cores, coresBand(s.Machine.CPUs), k)
			lines = append(lines, l.line(label, graph(minute, l.memory, memoryBand(s.Machine.RAM), k), cores))
		}
		return lines
	}}
}
