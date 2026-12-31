package top

import (
	"fmt"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

type list struct {
	name, amount string
	rows         []row
}

type row struct{ time, command, status, memory, agent, folder string }

const phrasesFrom = 56

// columnsOf depends on nothing but w, so no column moves while the numbers change.
func columnsOf(w int) (c struct{ command, status, memory, agent, folder int }) {
	c.status = len("working, longer than usual")
	if w < phrasesFrom {
		c.status = len("elsewhere")
	}
	rest := w - timeWidth - 2 - c.status - 2
	if w >= 66 {
		c.memory = len("40.0 GB")
		rest -= c.memory + 2
	}
	if w >= 90 {
		c.agent = len("OpenCode")
		rest -= c.agent + 2
	}
	c.command = min(24, max(0, rest))
	if w >= 74 {
		c.command = min(24, rest*3/5)
		c.folder = rest - c.command - 2
	}
	return c
}

func (l list) height() int {
	if len(l.rows) == 0 {
		return 0
	}
	return 1 + len(l.rows)
}

// draw uses at most n lines and says how many rows it had to leave out.
func (l list) draw(n, w int, k pen) []string {
	if len(l.rows) == 0 || n < 1 {
		return nil
	}
	name := k.bold(l.name)
	if n < min(3, l.height()) {
		return []string{name + "  " + fmt.Sprint(len(l.rows))}
	}
	c := columnsOf(w)
	line := func(r row) string {
		text := left(right(r.time, timeWidth), timeWidth+2) + left(cut(r.command, c.command), c.command) + "  " + left(cut(r.status, c.status), c.status)
		if c.memory > 0 {
			text += "  " + right(r.memory, c.memory)
		}
		if c.agent > 0 {
			text += "  " + left(cut(r.agent, c.agent), c.agent)
		}
		if c.folder > 0 {
			text += "  " + k.dim(cutPath(r.folder, c.folder))
		}
		return text
	}
	lines := []string{line(row{time: name, memory: k.dim(l.amount)})}
	rows := l.rows
	if n < l.height() {
		rows = rows[:n-2]
	}
	for _, r := range rows {
		lines = append(lines, line(r))
	}
	if hidden := len(l.rows) - len(rows); hidden > 0 {
		lines = append(lines, k.dim(fmt.Sprintf("and %d more", hidden)))
	}
	return lines
}

func runningList(jobs []state.Job, updated, now time.Time, w int, k pen) list {
	l := list{name: "Running", amount: "uses"}
	for _, j := range jobs {
		l.rows = append(l.rows, row{span(since(now, j.Started)), j.Command, doing(j, updated, now, w < phrasesFrom, k), gb(j.Footprint) + " GB", short(j.Agent), k.folder(j.Folder)})
	}
	return l
}

func waitingList(jobs []state.Job, updated, now time.Time, w int, k pen) list {
	l := list{name: "Waiting", amount: "needs"}
	for _, j := range jobs {
		l.rows = append(l.rows, row{span(since(now, j.Submitted)), j.Command, waitsFor(j, updated, now, w < phrasesFrom, k), gb(j.Estimate.Memory) + " GB", short(j.Agent), k.folder(j.Folder)})
	}
	return l
}

func doing(j state.Job, updated, now time.Time, brief bool, k pen) string {
	p, last := paceOf(j, updated)
	switch {
	case p == idle:
		return k.dim("idle " + coarse(since(now, last)))
	case p == slow && brief:
		return k.caution("slowed")
	case p == slow:
		return k.caution("slowed by other work")
	case p == elsewhere && brief:
		return "elsewhere"
	case p == elsewhere:
		return "working in another app"
	case brief || j.Estimate.Duration == 0:
		return k.well("working")
	}
	if left := j.Estimate.Duration - since(now, j.Started); left > 0 {
		return k.well("working") + ", " + roughly(left) + " left"
	}
	return k.well("working") + ", " + k.caution("longer than usual")
}

const inLine = "in line"

var reasons = map[sched.Reason]struct{ brief, full string }{
	sched.NeedsMemory: {"commands", "for other commands"},
	sched.NeedsApps:   {"apps", "for apps to free memory"},
	sched.NeedsMac:    {"idle Mac", "for an idle Mac"},
	sched.NeedsCores:  {"cores", "for free cores"},
	sched.TooHot:      {"cooling", "for the Mac to cool down"},
	sched.MemoryShort: {"memory", "for memory to free up"},
	sched.Behind:      {inLine, inLine},
	sched.NotItsTurn:  {inLine, inLine},
}

func waitsFor(j state.Job, updated, now time.Time, brief bool, k pen) string {
	if j.Decision.Start {
		return "starting"
	}
	if in := startsIn(j, updated, now); in > 0 {
		if brief {
			return "in " + roughly(in)
		}
		return "starts in " + roughly(in)
	}
	reason, known := reasons[j.Decision.Reason]
	if !known {
		return "unknown"
	}
	text := reason.full
	if brief {
		text = reason.brief
	}
	if reason.brief != inLine {
		text = k.caution(text)
	}
	return text
}

func short(agent string) string {
	first, _, _ := strings.Cut(agent, " ")
	return first
}

func (k pen) folder(path string) string { return place{home: k.home}.name(path) }

func roughly(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	return "~" + coarse(d.Round(time.Minute))
}
