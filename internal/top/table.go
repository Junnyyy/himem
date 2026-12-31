package top

import (
	"fmt"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

// The three tables share one grid, so an eye that goes down the page finds the same kind of
// thing in the same place. The first heading names the table: "Running 2m05s".
type table struct {
	head []string
	rows [][]string
	note string // explains the first row
}

const (
	timeWidth   = 7
	everyColumn = 96 // the least width that shows every fact of a command
)

const (
	timeCell = iota
	commandCell
	stateCell
	memoryCell
	figureCell
	moreCell
	meterCell
	agentCell
	folderCell
	cells
)

// grid gives each cell its width, and zero to those that a narrow screen leaves out. It depends
// on nothing but w, so no column moves while the numbers change.
func grid(w int) [cells]int {
	g := [cells]int{timeCell: timeWidth, memoryCell: 9, figureCell: 7, stateCell: 9, moreCell: 7, meterCell: 8, agentCell: 8}
	for _, drop := range []struct{ cell, below int }{{meterCell, 110}, {moreCell, everyColumn}, {agentCell, 74}, {memoryCell, 54}, {figureCell, 42}, {stateCell, 30}} {
		if w < drop.below {
			g[drop.cell] = 0
		}
	}
	if w >= everyColumn {
		g[agentCell] = 10
	}
	rest := w
	for _, n := range g {
		if n > 0 {
			rest -= n + 2
		}
	}
	g[commandCell] = max(0, rest)
	if g[agentCell] > 0 {
		g[commandCell] = min(24, rest*11/20)
		g[folderCell] = rest - g[commandCell] - 2
	}
	return g
}

func aligned(cells []string, g [cells]int) string {
	var b strings.Builder
	for i, text := range cells {
		if g[i] == 0 {
			continue
		}
		switch i {
		case timeCell, memoryCell, figureCell, moreCell:
			text = right(text, g[i])
		case folderCell:
			text = cutPath(text, g[i])
		default:
			text = left(cut(text, g[i]), g[i])
		}
		b.WriteString(text + "  ")
	}
	return strings.TrimRight(b.String(), " ")
}

// height is the number of lines that shows all of t.
func (t table) height(w int) int {
	if len(t.rows) == 0 {
		return 0
	}
	return 1 + len(t.rows) + len(t.notes(w))
}

func (t table) notes(w int) []string {
	if t.note == "" {
		return nil
	}
	return wrap(t.note, w)
}

// draw uses at most n lines and says how many rows it had to leave out.
func (t table) draw(n, w int, k pen) []string {
	if len(t.rows) == 0 || n < 1 {
		return nil
	}
	if n < 2 || n == 2 && len(t.rows) > 1 {
		commands := " command"
		if len(t.rows) > 1 {
			commands += "s"
		}
		return []string{k.bold(t.head[timeCell]) + "  " + fmt.Sprint(len(t.rows)) + commands}
	}
	g := grid(w)
	head := []string{k.bold(t.head[timeCell])}
	for _, text := range t.head[1:] {
		head = append(head, k.dim(text))
	}
	lines := []string{aligned(head, g)}
	n--
	notes := t.notes(w)
	if n < len(notes)+min(2, len(t.rows)) {
		notes = nil
	}
	n -= len(notes)
	rows := t.rows
	if len(rows) > n {
		rows = rows[:n-1]
	}
	for _, cells := range rows {
		lines = append(lines, aligned(cells, g))
	}
	if left := len(t.rows) - len(rows); left > 0 {
		lines = append(lines, k.dim(fmt.Sprintf("and %d more", left)))
	}
	return append(lines, notes...)
}

func (t table) section(w int, want [rounds]int, k pen) section {
	return section{want: want, least: 1, draw: func(n int) []string { return t.draw(n, w, k) }}
}

func (t table) now(w int, k pen) section {
	return t.section(w, wantFrom(runsAndWaits, t.height(w)), k)
}

func (t table) past(w int, k pen) section {
	want := wantFrom(thePast, t.height(w))
	want[lastEnded] = min(5, t.height(w))
	return t.section(w, want, k)
}

func runningTable(s state.State, jobs []state.Job, now time.Time, k pen) table {
	heading, agent := k.agent(s.Jobs)
	t := table{head: []string{"Running", "command", "state", "memory GB", "cores", "usual", "", heading, "folder"}}
	for _, j := range jobs {
		p, last := paceOf(j, s.Updated)
		word := string(p)
		switch p {
		case idle:
			word = k.dim("idle " + coarse(since(now, last)))
		case slow:
			word = k.caution(word)
		case working:
			word = k.well(word)
		}
		memory, usual, along := k.agents(right(gb(j.Footprint), 4))+"     ", "-", ""
		if j.Estimate.Memory > 0 {
			memory = k.agents(right(gb(j.Footprint), 4)) + k.dim("/"+left(gb(j.Expected()), 4))
		}
		if j.Estimate.Duration > 0 {
			usual = span(j.Estimate.Duration)
			style := k.well
			if p == slow || since(now, j.Started) > j.Estimate.Duration {
				style = k.caution
			}
			along = bar(float64(since(now, j.Started))/float64(j.Estimate.Duration), 8, "━", style, k)
		}
		t.rows = append(t.rows, []string{span(since(now, j.Started)), j.Command, word, memory, k.agents(fmt.Sprintf("%.1f", j.Cores)), usual, along, agent(j), k.folder(j.Folder)})
	}
	return t
}

func waitingTable(s state.State, jobs []state.Job, now time.Time, k pen) table {
	heading, agent := k.agent(s.Jobs)
	t := table{head: []string{"Waiting", "command", "waits for", "needs GB", "starts", "", "", heading, "folder"}}
	for i, j := range jobs {
		starts, why := k.dim("unknown"), words.Why(j.Decision.Reason)
		if i == 0 && why != "" {
			t.note = k.dim("First in line: ") + why
		}
		if j.Decision.Start {
			starts = "now"
		} else if in := startsIn(j, s.Updated, now); in > 0 {
			starts = "~" + span(in)
		}
		lacks := waitsFor[j.Decision.Reason]
		if lacks != itsTurn {
			lacks = k.caution(lacks)
		}
		t.rows = append(t.rows, []string{span(since(now, j.Submitted)), j.Command, lacks, fmt.Sprintf("%-4s", gb(j.Estimate.Memory)), starts, "", "", agent(j), k.folder(j.Folder)})
	}
	return t
}

func finishedTable(past []state.Past, now time.Time, k pen) table {
	t := table{head: []string{"Ended", "command", "result", "peak GB", "waited", "ran", "", "agent", "folder"}}
	for _, p := range past {
		result, waited, ran := outcome(p)
		switch {
		case result == neverRan:
		case p.Exit == 0:
			result = k.well(result)
		case p.Exit > 0 && !state.ToldToEnd(p.Exit):
			result = k.wrong(result)
		}
		peak := " -"
		if p.Peak > 0 {
			peak = gb(p.Peak)
		}
		t.rows = append(t.rows, []string{coarse(since(now, p.Ended)) + " ago", p.Command, result, fmt.Sprintf("%-4s", peak), waited, ran, "", short(p.Agent), k.folder(p.Folder)})
	}
	return t
}
