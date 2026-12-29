package top

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

const pageWidth = 79

// Longer lists end here, so that the answer stays short. Commands of the reader's own folder
// show anyway.
const (
	maxWaiting  = 5
	maxRunning  = 8
	maxFinished = 10
)

func more(b *strings.Builder, hidden int) {
	if hidden > 0 {
		fmt.Fprintf(b, "%d more in other folders: see `himem status --json`.\n", hidden)
	}
}

// Status answers `himem status`, or `himem status --json` when asJSON is set. dir is ~/.himem.
// An error is a complete message, and means that nothing was written to out.
func Status(out io.Writer, dir string, asJSON bool) error {
	now := time.Now()
	s, err := observe(dir)
	if err != nil && !ordinary(err) {
		return err
	}
	if asJSON {
		return writeJSON(out, s, now)
	}
	text := ""
	if err != nil {
		text = fold("", err.Error())
	} else {
		var at place
		at.home, _ = os.UserHomeDir()
		at.dir, _ = unix.Getwd() // the daemon has the path without links, and os.Getwd can give $PWD
		text = status(see(s, now), now, at)
	}
	_, err = io.WriteString(out, text)
	return err
}

func status(s view, now time.Time, at place) string {
	var b strings.Builder
	b.WriteString("himem starts the heavy commands of coding agents when this Mac has room.\n")
	waiting, running := split(s.Jobs)
	switch {
	case len(s.Jobs)+s.ended == 0 && stale(s.State, now):
		b.WriteString(fold("", "Now: himem knows of nothing waiting or running. It last looked "+coarse(since(now, s.Updated))+
			" ago, and starts by itself with the next heavy command."))
	case stale(s.State, now):
		b.WriteString(fold("", "himem last looked "+coarse(since(now, s.Updated))+" ago, so what follows is old."))
		unfinished(&b, waiting, running, s.ended, at)
	case len(s.Jobs) == 0:
		b.WriteString("Now: nothing is waiting or running.\n")
	default:
		fmt.Fprintf(&b, "Now: %d waiting, %d running.", len(waiting), len(running))
		if len(waiting) == 0 {
			b.WriteString(" himem is holding nothing back.")
		}
		b.WriteString("\n")
		queue(&b, s.State, waiting, now, at)
		progress(&b, s.State, running, now, at)
	}
	finished(&b, s.Recent, now, at)
	return b.String()
}

func unfinished(b *strings.Builder, waiting, running []state.Job, ended int, at place) {
	b.WriteString("\nNOT FINISHED WHEN HIMEM LAST LOOKED\n")
	for _, j := range waiting {
		b.WriteString(title("-", j, at))
		b.WriteString("  It was waiting.\n")
	}
	for _, j := range running {
		b.WriteString(title("-", j, at))
		b.WriteString("  It was running.\n")
	}
	if ended > 0 {
		b.WriteString(fold("", endedSince(ended)))
	}
	if len(waiting) > 0 {
		b.WriteString("A waiting command calls himem again by itself, so keep it running.\n")
	}
}

func endedSince(n int) string {
	if n == 1 {
		return "The process of 1 more command has ended since, but others that it started may still run."
	}
	return fmt.Sprintf("The processes of %d more commands have ended since, but others that they started may still run.", n)
}

func queue(b *strings.Builder, s state.State, waiting []state.Job, now time.Time, at place) {
	if len(waiting) == 0 {
		return
	}
	b.WriteString("\nWAITING, in queue order\n")
	hidden, queued := 0, 0
	for _, j := range waiting {
		if !j.Decision.Start {
			queued++
		}
	}
	for i, j := range waiting {
		if i >= maxWaiting && !at.here(j.Folder) {
			hidden++
			continue
		}
		b.WriteString(title("-", j, at))
		text := "Waiting for " + span(since(now, j.Submitted))
		if j.Decision.Start {
			b.WriteString(fold("  ", text+". It is starting now."))
			continue
		}
		if j.Decision.Position > 0 {
			text += fmt.Sprintf(", position %d of %d for now", j.Decision.Position, queued)
		}
		text += "."
		if why := words.Why(j.Decision.Reason); why != "" {
			text += " " + why
		}
		if memory(j.Decision.Reason) && j.Estimate.Memory > s.ForAgents {
			need, room := apart(j.Estimate.Memory, max(0, s.ForAgents))
			text += " It is expected to need " + need + ", and there is room for " + room + "."
		}
		b.WriteString(fold("  ", text))
		b.WriteString(fold("  ", "Expected start: "+start(j, s.Updated, now)))
	}
	more(b, hidden)
	b.WriteString(fold("", "A waiting command starts by itself. Keep it running and do not start a second copy."))
}

func memory(r sched.Reason) bool {
	return r == sched.NeedsMemory || r == sched.NeedsApps || r == sched.NeedsMac
}

func start(j state.Job, updated, now time.Time) string {
	if j.Decision.Wait == 0 {
		return "not known yet."
	}
	if in := startsIn(j, updated, now); in > 0 {
		return "in about " + span(in) + "."
	}
	return "not known. The last estimate has passed."
}

func progress(b *strings.Builder, s state.State, running []state.Job, now time.Time, at place) {
	if len(running) == 0 {
		return
	}
	b.WriteString("\nRUNNING\n")
	quiet, hidden := false, 0
	for i, j := range running {
		if i >= maxRunning && !at.here(j.Folder) {
			hidden++
			continue
		}
		b.WriteString(title("-", j, at))
		text := "Running for " + span(since(now, j.Started))
		if j.Estimate.Duration > 0 {
			text += ", usually about " + span(j.Estimate.Duration)
		}
		if unscheduled(j) {
			text += ", started without scheduling"
		}
		p, last := paceOf(j, s.Updated)
		switch p {
		case working:
			text += ". Making progress, with " + cores(j.Cores) + " and " + gb(j.Footprint) + " GB of memory."
			text += expects(j)
		case slow:
			text += ". Slow, not stuck: other work holds the processor. It gets " + cores(j.Cores)
			if j.Demand > j.Cores {
				text += fmt.Sprintf(" and could use %.1f", j.Demand)
			}
			text += "." + expects(j)
		case elsewhere:
			text += ". Its work runs in another process, such as Docker's, so himem cannot see its progress."
		case idle:
			quiet = true
			text += ". No progress for " + span(since(now, last)) + ": it has hardly used the processor or read from disk."
		}
		b.WriteString(fold("  ", text))
	}
	more(b, hidden)
	if s.Thermal == mac.ThermalHeavy {
		b.WriteString(fold("", "The Mac is hot, so its processor runs slower and every command takes longer. That is normal under a long load."))
	}
	if quiet {
		b.WriteString(fold("", "No progress is normal for a server or a watcher that has nothing to do. A build or a test in that state may be stuck."))
	}
}

// expects explains why others wait for memory that this job does not use yet.
func expects(j state.Job) string {
	if j.Estimate.Memory < j.Footprint+sched.GiB/2 {
		return ""
	}
	return " It is expected to need " + gb(j.Estimate.Memory) + " GB."
}

func cores(n float64) string {
	if n > 0.95 && n < 1.05 {
		return "1.0 core"
	}
	return fmt.Sprintf("%.1f cores", n)
}

func finished(b *strings.Builder, recent []state.Past, now time.Time, at place) {
	if len(recent) == 0 {
		return
	}
	b.WriteString("\nFINISHED, newest first\n")
	fmt.Fprintf(b, "  %-9s  %-7s  %-6s  %-6s  %s\n", "result", "ended", "waited", "ran", "command")
	never, alone, hidden := false, false, 0
	for i, p := range recent {
		if i >= maxFinished && !at.here(p.Folder) {
			hidden++
			continue
		}
		result, waited, ran := outcome(p)
		never = never || result == neverRan
		command := cut(p.Command, 24)
		if p.Unscheduled {
			alone = true
			command += "*"
		}
		line := fmt.Sprintf("  %-9s  %-7s  %-6s  %-6s  %s", result, coarse(since(now, p.Ended))+" ago", waited, ran, command)
		b.WriteString(line + "  " + cutPath(at.name(p.Folder), pageWidth-2-width(line)) + "\n")
	}
	more(b, hidden)
	if never {
		b.WriteString(fold("", "\"never ran\" means that it was stopped while it waited. It did nothing, so it is safe to run again."))
	}
	if alone {
		b.WriteString("* started without scheduling.\n")
	}
}

const neverRan = "never ran"

// outcome leaves the times blank that the state does not hold.
func outcome(p state.Past) (result, waited, ran string) {
	result = "unknown"
	if p.Exit >= 0 { // the daemon could not read the status of the others
		result = fmt.Sprintf("exit %d", p.Exit)
	}
	switch {
	case !p.Started.IsZero():
		return result, span(since(p.Started, p.Submitted)), span(since(p.Ended, p.Started))
	case p.Unscheduled:
		return result, "-", "-"
	}
	return neverRan, span(since(p.Ended, p.Submitted)), "-"
}

// title is a line that lets an agent recognise its own command.
func title(mark string, j state.Job, at place) string {
	head := mark + " `" + cut(j.Command, 34) + "` in "
	tail := fmt.Sprintf(", pid %d", j.PID)
	if j.Agent != "" {
		tail = ", for " + cut(j.Agent, 12) + tail
	}
	return head + cutPath(at.name(j.Folder), pageWidth-width(head+tail)) + tail + "\n"
}

// fold breaks text into lines of at most pageWidth columns, so an 80 column page holds them.
func fold(indent, text string) string {
	return indent + strings.Join(wrap(text, pageWidth-width(indent)), "\n"+indent) + "\n"
}
