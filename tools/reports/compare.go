package main

import (
	"fmt"
	"io"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
)

const replays = 16

const aboutReplay = `The commands of the report, started again in simulated time by this checkout's internal/sched.
Each figure is the median of %d replays that vary the gaps between commands, with the range in brackets.
Compare two checkouts only where their ranges do not overlap, and only if both tables agree.
Commands that ran: %d. Cancelled while they waited: %d. Left out, because they still waited or have no time: %d.

WHAT IT ASSUMES
An agent submits its next command when an earlier one has ended, after the same gap. A gap over a minute keeps its time of day.
A command runs as long and peaks as high whenever it starts. Swapping costs no time here.
Each kind of agent is one session if the log names none, and projects share what himem knows about a family of commands.
Apps use the same memory at the same time of day. The log shows it only when a command starts and at the lowest point of a run.
Over RAM is demand above what left %s GB free. That is the least seen without a warning, or a sixteenth of RAM if that is less.
The memory rows of the logged column come from the same model, applied to the logged starts.
`

var measures = []struct {
	name  string
	value func(w workload, o outcome) float64
}{
	{"total wait, min", func(w workload, o outcome) float64 { return minutes(w.waitsOf(o, everything)) }},
	{"95th percentile wait, s", func(w workload, o outcome) float64 { return quantile(w.waitsOf(o, everything), 0.95) }},
	{"median wait, s", func(w workload, o outcome) float64 { return quantile(w.waitsOf(o, everything), 0.5) }},
	{"longest wait, s", func(w workload, o outcome) float64 { return quantile(w.waitsOf(o, everything), 1) }},
	{"waits of 1 s or more", func(w workload, o outcome) float64 {
		waits := w.waitsOf(o, everything)
		i, _ := slices.BinarySearch(waits, time.Second)
		return float64(len(waits) - i)
	}},
	{"total wait of runs up to 10 s, min", func(w workload, o outcome) float64 {
		return minutes(w.waitsOf(o, func(t task) bool { return t.Duration <= 10*time.Second }))
	}},
	{"total wait of runs up to 1 GB, min", func(w workload, o outcome) float64 {
		return minutes(w.waitsOf(o, func(t task) bool { return t.Peak <= sched.GiB }))
	}},
	{"over RAM because runs overlapped, s", func(_ workload, o outcome) float64 { return o.overlapped.time.Seconds() }},
	{"over RAM because runs overlapped, GB-s", func(_ workload, o outcome) float64 { return o.overlapped.gbSeconds }},
	{"over RAM for any reason, s", func(_ workload, o outcome) float64 { return o.over.time.Seconds() }},
	{"over RAM for any reason, GB-s", func(_ workload, o outcome) float64 { return o.over.gbSeconds }},
	{"held back in vain while a command waits, GB-min", func(_ workload, o outcome) float64 { return o.unusedGBSeconds / 60 }},
	{"starts while over RAM", func(_ workload, o outcome) float64 { return float64(o.startsOver) }},
	{"commands that ended", func(_ workload, o outcome) float64 { return float64(o.finished) }},
	{"first to last, h", func(w workload, o outcome) float64 { return o.last.Sub(w.tasks[0].Submitted).Hours() }},
}

func everything(task) bool { return true }

func (w workload) waitsOf(o outcome, of func(task) bool) (waits []time.Duration) {
	for i, t := range w.tasks {
		if !t.Stopped && of(t) {
			waits = append(waits, o.waits[i])
		}
	}
	slices.Sort(waits)
	return waits
}

func minutes(waits []time.Duration) (sum float64) {
	for _, d := range waits {
		sum += d.Minutes()
	}
	return sum
}

func quantile(waits []time.Duration, q float64) float64 {
	if len(waits) == 0 {
		return 0
	}
	return waits[int(q*float64(len(waits)-1))].Seconds()
}

func replay(out io.Writer, r Report) error {
	w, err := workloadOf(r)
	if err != nil {
		return err
	}
	cancelled := 0
	for _, t := range w.tasks {
		if t.Stopped {
			cancelled++
		}
	}
	fmt.Fprintf(out, aboutReplay, replays, len(w.tasks)-cancelled, cancelled, w.leftOut, gb(w.edge))
	for _, sh := range assumedShapes {
		fmt.Fprintf(out, "\n%s\n", sh.name)
		if err := w.compare(out, sh); err != nil {
			return err
		}
	}
	return nil
}

func (w workload) compare(out io.Writer, sh shape) error {
	s := w.supply(sh)
	logged := w.replayAsLogged(s, sh)
	for i, t := range w.tasks {
		logged.waits[i] = t.Wait
	}
	fmt.Fprintf(out, "Commands for which this checkout expects as much memory as the log says: %d.\n", logged.estimates)
	if share, ok := w.foresight(sh); ok {
		fmt.Fprintf(out, "Memory readings at starts alone tell a command that met a warning from one that did not in %.0f%% of pairs. A guess gets 50%%.\n", 100*share)
	}
	columns := [][]outcome{{logged}}
	for _, p := range []policy{sched.Decide, noLimit, oneAtATime} {
		var runs []outcome
		for seed := range replays {
			runs = append(runs, w.replay(s, sh, p, uint64(seed)))
		}
		columns = append(columns, runs)
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "\tLOGGED\tTHIS CHECKOUT\tNO LIMIT\tONE AT A TIME")
	for _, m := range measures {
		fmt.Fprint(table, m.name)
		for _, runs := range columns {
			var values []float64
			for _, o := range runs {
				values = append(values, m.value(w, o))
			}
			slices.Sort(values)
			fmt.Fprintf(table, "\t%.1f", values[len(values)/2])
			if len(values) > 1 {
				fmt.Fprintf(table, " (%.1f to %.1f)", values[0], values[len(values)-1])
			}
		}
		fmt.Fprintln(table)
	}
	return table.Flush()
}
