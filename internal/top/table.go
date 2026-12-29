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
	timeCell = iota
	memoryCell
	figureCell
	stateCell
	moreCell
	agentCell
	commandCell
	folderCell
)

// grid gives each cell its width, and zero to those that a narrow screen leaves out. It depends
// on nothing but w, so no column moves while the numbers change.
func grid(w int) [8]int {
	g := [8]int{timeCell: 7, memoryCell: 9, figureCell: 7, stateCell: 9, moreCell: 7, agentCell: 8}
	for _, drop := range []struct{ cell, below int }{{moreCell, 96}, {agentCell, 74}, {memoryCell, 54}, {figureCell, 42}, {stateCell, 30}} {
		if w < drop.below {
			g[drop.cell] = 0
		}
	}
	if w >= 96 {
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
		g[commandCell] = min(30, rest*11/20)
		g[folderCell] = rest - g[commandCell] - 2
	}
	return g
}

func row(cells []string, g [8]int) string {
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
func (t table) height() int {
	switch {
	case len(t.rows) == 0:
		return 0
	case t.note != "":
		return len(t.rows) + 2
	}
	return len(t.rows) + 1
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
	lines := []string{row(head, g)}
	n--
	note := t.note != "" && n >= 3
	if note {
		n--
	}
	rows := t.rows
	if len(rows) > n {
		rows = rows[:n-1]
	}
	for _, cells := range rows {
		lines = append(lines, row(cells, g))
	}
	if left := len(t.rows) - len(rows); left > 0 {
		lines = append(lines, k.dim(fmt.Sprintf("and %d more", left)))
	}
	if note {
		lines = append(lines, k.dim(t.note))
	}
	return lines
}

// share deals n lines out one at a time, so that neither table starves the other.
func share(n, wantA, wantB int) (a, b int) {
	for n > 0 && (a < wantA || b < wantB) {
		if a < wantA {
			a, n = a+1, n-1
		}
		if b < wantB && n > 0 {
			b, n = b+1, n-1
		}
	}
	return a, b
}

func runningTable(s state.State, jobs []state.Job, now time.Time, k pen) table {
	heading, agent := k.agent(s.Jobs)
	t := table{head: []string{"Running", "memory GB", "cores", "state", "usual", heading, "command", "folder"}}
	for _, j := range jobs {
		p, last := paceOf(j, s.Updated)
		word := string(p)
		switch p {
		case idle:
			word = k.dim("idle " + coarse(since(now, last)))
		case slow:
			word = k.bold(word)
		}
		memory, usual := fmt.Sprintf("%4s     ", gb(j.Footprint)), "-"
		if j.Estimate.Memory > 0 {
			memory = fmt.Sprintf("%4s/%-4s", gb(j.Footprint), gb(j.Estimate.Memory))
		}
		if j.Estimate.Duration > 0 {
			usual = span(j.Estimate.Duration)
		}
		t.rows = append(t.rows, []string{span(since(now, j.Started)), memory, fmt.Sprintf("%.1f", j.Cores), word, usual, agent(j), j.Command, k.folder(j.Folder)})
	}
	return t
}

func waitingTable(s state.State, jobs []state.Job, now time.Time, k pen) table {
	heading, agent := k.agent(s.Jobs)
	t := table{head: []string{"Waiting", "needs GB", "starts", "waits for", "", heading, "command", "folder"}}
	for i, j := range jobs {
		starts, why := "unknown", words.Why(j.Decision.Reason)
		if i == 0 && why != "" {
			t.note = "First in line: " + why
		}
		if j.Decision.Start {
			starts = "now"
		} else if in := startsIn(j, s.Updated, now); in > 0 {
			starts = "~" + span(in)
		}
		t.rows = append(t.rows, []string{span(since(now, j.Submitted)), fmt.Sprintf("%-4s", gb(j.Estimate.Memory)), starts, waitsFor[j.Decision.Reason], "", agent(j), j.Command, k.folder(j.Folder)})
	}
	return t
}

func finishedTable(past []state.Past, now time.Time, k pen) table {
	t := table{head: []string{"Ended", "peak GB", "waited", "result", "ran", "agent", "command", "folder"}}
	for _, p := range past {
		result, waited, ran := outcome(p)
		if p.Exit > 0 && result != neverRan {
			result = k.bold(result)
		}
		peak := " -"
		if p.Peak > 0 {
			peak = gb(p.Peak)
		}
		t.rows = append(t.rows, []string{coarse(since(now, p.Ended)) + " ago", fmt.Sprintf("%-4s", peak), waited, result, ran, short(p.Agent), p.Command, k.folder(p.Folder)})
	}
	return t
}
