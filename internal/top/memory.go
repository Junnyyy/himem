package top

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

// holdings shows what holds the memory now and, on the same scale, what the first command in line
// needs. waiting is in queue order.
func holdings(s state.State, waiting []state.Job, w, gap int, k pen) section {
	l, now := ledgerOf(w), sampleOf(s)
	soon := expected(s)
	rest := max(0, free(s.Machine)-soon)

	total, room := gb(s.Machine.RAM)+" GB", "room for "+k.bold(gb(max(0, s.ForAgents)))+" GB"
	title := k.bold("Memory")
	used := fmt.Sprintf("%.1f of %d cores", now.cores, s.Machine.CPUs)
	if width("agents use "+used) <= max(l.cores, l.memory-22) {
		used = "agents use " + used
	}
	cores := func(n int) string { return bar(now.cores/float64(s.Machine.CPUs), n, "█", k.agents, k) }

	var rows []row
	taken := 0
	oneLine := gap == 0 && l.cores == 0 && l.time > 0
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
		taken = end
		rows = append(rows, row{titleRow, l.line(title, ends(size, room+" more", l.memory), k.bold(used))}, row{stripRow, l.line(k.bold("now"), strip, cores(l.cores))})
	}
	if !oneLine && len(waiting) > 0 {
		rows = append(rows, row{nextRow, l.line("next", need(s, waiting[0], taken, l.memory, k), "")})
	}
	for _, text := range legend(now, soon, rest, w-l.time, k) {
		rows = append(rows, row{legendRow, l.line("", text, "")})
	}
	if l.cores == 0 {
		text := used
		if n := min(40, l.memory-width(used)-2); l.time == 0 {
			text = "Cores  " + used
		} else if n >= 5 {
			text = cores(n) + "  " + used
		}
		rows = append(rows, row{coresRow, l.line(k.bold("Cores"), text, "")})
	}
	want := from(theMac, len(rows))
	if gap == 0 { // in a short window the commands come before the rest of the figures
		for round := range thePast {
			want[round] = 2
		}
	}
	return section{want: want, least: 1, draw: func(n int) []string {
		kept := slices.Clone(rows)
		for last := nextRow; len(kept) > max(1, n); last-- {
			kept = slices.DeleteFunc(kept, func(r row) bool { return r.kind == last })
		}
		var lines []string
		for _, r := range kept {
			lines = append(lines, r.text)
		}
		return lines
	}}
}

type row struct {
	kind int
	text string
}

// The rows of holdings. When lines are short, the last of these goes first.
const (
	stripRow = iota
	titleRow
	coresRow
	legendRow
	nextRow
)

// memoryStrip draws all memory of the Mac, and returns the column where the free part begins.
func memoryStrip(s state.State, now sample, soon sched.Bytes, w int, k pen) (strip string, taken int) {
	held := memoryBand(s.Machine.RAM)(now)
	for _, part := range []struct {
		glyph string
		style func(string) string
		end   float64
	}{{"▓", k.apps, held.apps}, {"█", k.agents, held.all}, {"▒", k.agents, held.all + share(soon, s.Machine.RAM)}} {
		if n := scale(part.end, w) - taken; n > 0 {
			strip += part.style(strings.Repeat(part.glyph, n))
			taken += n
		}
	}
	return strip + k.dim(strings.Repeat("·", w-taken)), taken
}

// need draws the memory that j waits to get, below the strip. It ends where the memory begins that
// himem keeps free, so the part below the free memory fits, and the rest is what others hold.
func need(s state.State, j state.Job, taken, w int, k pen) string {
	kept := s.Machine.Free - sched.Room(sched.Snapshot{Machine: s.Machine})
	end := scale(1-share(kept, s.Machine.RAM), w)
	start := max(0, min(scale(1-share(kept+j.Estimate.Memory, s.Machine.RAM), w), end-1))
	lacks := max(0, min(taken, end)-start)
	size, space := gb(j.Estimate.Memory)+" GB", start-2
	name := j.Command + " needs " + size
	if width(name) > space {
		name = cut(j.Command, space-width(size)-1) + " " + size
	}
	if space < width(size)+5 {
		name = ""
	}
	return left(name, start) + k.held(strings.Repeat("╍", lacks)) + k.agents(strings.Repeat("━", end-start-lacks))
}

func legend(now sample, soon, rest sched.Bytes, w int, k pen) []string {
	apps := gb(now.apps)
	if now.apps < 0 {
		apps = "-"
	}
	parts := func(appsName, soonName string) []string {
		return []string{
			k.apps("▓") + " " + appsName + " " + right(apps, 4), k.agents("█") + " agents " + right(gb(now.agents), 4),
			k.agents("▒") + " " + soonName + " " + right(gb(soon), 4), k.dim("·") + " left " + right(gb(rest), 4),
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
		return band{apps: share(max(0, s.apps), ram), all: share(used, ram)}
	}
}

func coresBand(cpus int) func(sample) band {
	return func(s sample) band { return band{all: s.cores / float64(cpus)} }
}

const minutesShown = int(remembered / (4 * tick))

// earlier continues the strips of holdings into the past, a line for each minute, newest first.
func earlier(s state.State, past trend, w int, k pen) section {
	l := ledgerOf(w)
	if l.time == 0 {
		return section{}
	}
	return section{want: from(thePast, 1+minutesShown), least: 3, draw: func(n int) []string {
		n = min(n-1, minutesShown)
		cores := ""
		if l.cores > 0 {
			cores = k.dim("cores")
		}
		lines := []string{l.line(k.bold("Earlier"), k.dim(ends("memory", "since himem top opened", l.memory)), cores)}
		seen := past.ticks(4 * n)
		for i := range n {
			minute := seen[4*i : 4*i+4]
			label := ""
			for _, one := range minute {
				if !one.at.IsZero() {
					label = k.dim(fmt.Sprintf("%dm ago", i+1))
				}
			}
			cores := graph(minute, l.cores, coresBand(s.Machine.CPUs), k)
			lines = append(lines, l.line(label, graph(minute, l.memory, memoryBand(s.Machine.RAM), k), cores))
		}
		return lines
	}}
}
