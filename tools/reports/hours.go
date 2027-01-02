package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

const longRun = 20 * time.Minute

type totals struct {
	name                        string
	commands, gaveUp            int
	waits                       []time.Duration
	running                     time.Duration
	untimed                     int
	peaks, smallWaited          int
	pressures, warned, critical int
	readings                    int
	lowestFree, swapped         sched.Bytes
	swaps                       int
	compressor                  int
}

func hours(out io.Writer, r Report) error {
	runs := entries(r)
	if len(runs) == 0 {
		fmt.Fprintln(out, "The report holds no commands.")
		return nil
	}
	slices.SortStableFunc(runs, func(a, b entry) int { return a.Submitted.Compare(b.Submitted) })
	dated := slices.DeleteFunc(slices.Clone(runs), func(e entry) bool { return e.Submitted.IsZero() })
	fmt.Fprintln(out, "BY HOUR IN WHICH A COMMAND WAS SUBMITTED")
	table(out, "HOUR", group(dated, func(e entry) string { return e.Submitted.Format("2 Jan 2006 15h") }))
	if undated := len(runs) - len(dated); undated > 0 {
		fmt.Fprintf(out, "Commands without a time, left out above: %d\n", undated)
	}
	fmt.Fprintln(out, "\nBY VERSION OF HIMEM THAT LOGGED IT")
	version := matching(allowedBuildVersion)
	table(out, "VERSION", group(runs, func(e entry) string {
		if e.unfinished {
			return "not finished"
		}
		return cmp.Or(version(nil, e.Build), "unknown")
	}))
	fmt.Fprintf(out, "\nRUNS OF %s OR MORE\n", length(longRun))
	longRuns(out, dated)
	return nil
}

func group(runs []entry, key func(entry) string) []*totals {
	var all []*totals
	byName := map[string]*totals{}
	for _, e := range runs {
		t := byName[key(e)]
		if t == nil {
			t = &totals{name: key(e)}
			byName[t.name] = t
			all = append(all, t)
		}
		t.add(e)
	}
	return all
}

func (t *totals) add(e entry) {
	t.commands++
	if e.Wait >= time.Second {
		t.waits = append(t.waits, e.Wait)
	}
	if e.Stopped && !e.unfinished {
		t.gaveUp++
	}
	if !e.Stopped {
		if e.Duration >= 0 {
			t.running += e.Duration
		} else {
			t.untimed++
		}
		if e.Peak > 0 && !e.Incomplete && !e.unfinished {
			t.peaks++
			if e.Peak <= sched.GiB && e.Wait >= time.Minute {
				t.smallWaited++
			}
		}
	}
	if e.Pressure > 0 {
		t.pressures++
		if e.Pressure >= mac.PressureWarning {
			t.warned++
		}
		if e.Pressure >= mac.PressureCritical {
			t.critical++
		}
	}
	if readMemory(e.Run) {
		if t.readings == 0 || e.LowestFree < t.lowestFree {
			t.lowestFree = e.LowestFree
		}
		t.readings++
	}
	if readMemory(e.Run) || e.SwapOut > 0 {
		t.swaps++
		t.swapped = max(t.swapped, e.SwapOut)
	}
	t.compressor = max(t.compressor, e.HighestCompressorShare)
}

func table(out io.Writer, name string, rows []*totals) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, name+"\tCOMMANDS\tSUM OF RUN TIMES\tWAITED >=1 S\tMEDIAN OF THOSE\tLONGEST\tSTOPPED WHILE WAITING\tUP TO 1 GB, WAITED >=1 MIN\tWARNING OR CRITICAL\tCRITICAL\tLOWEST FREE GB\tMOST SWAP GB\tHIGHEST COMPRESSOR %")
	untimed := 0
	for _, t := range rows {
		untimed += t.untimed
		slices.Sort(t.waits)
		middle, longest := "-", "-"
		if n := len(t.waits); n > 0 {
			middle, longest = length(t.waits[n/2]), length(t.waits[n-1])
		}
		fmt.Fprintln(w, strings.Join([]string{
			t.name, strconv.Itoa(t.commands), length(t.running), strconv.Itoa(len(t.waits)), middle, longest, strconv.Itoa(t.gaveUp),
			ifKnown(t.peaks, strconv.Itoa(t.smallWaited)), ifKnown(t.pressures, strconv.Itoa(t.warned)), ifKnown(t.pressures, strconv.Itoa(t.critical)),
			ifKnown(t.readings, gb(t.lowestFree)), ifKnown(t.swaps, gb(t.swapped)), percent(t.compressor),
		}, "\t"))
	}
	w.Flush()
	if untimed > 0 {
		fmt.Fprintf(out, "Commands with an impossible run time, left out of the sums: %d\n", untimed)
	}
}

func ifKnown(readings int, text string) string {
	if readings == 0 {
		return "-"
	}
	return text
}

func longRuns(out io.Writer, runs []entry) {
	found := false
	for _, e := range runs {
		if e.Stopped || e.Duration < longRun {
			continue
		}
		found = true
		start, end := e.Submitted.Add(e.Wait), e.Submitted.Add(e.Wait+e.Duration)
		var behind, gaveUp int
		var waited time.Duration
		for _, o := range runs {
			from, to := later(o.Submitted, start), earlier(o.Submitted.Add(o.Wait), end)
			if o.Wait >= time.Second && to.After(from) {
				behind++
				waited += to.Sub(from)
				if o.Stopped && !o.unfinished {
					gaveUp++
				}
			}
		}
		ran, soFar := length(e.Duration), ""
		if e.unfinished {
			soFar = " so far"
		}
		total := length(waited)
		if waited > 0 && waited < time.Second {
			total = "<1s"
		}
		fmt.Fprintf(out, "%s  ran %s, %s%s. Commands that waited meanwhile: %d, for %s in all. Stopped before they started: %d.\n",
			start.Format("2 Jan 2006 15:04"), ran, e.highest(), soFar, behind, total, gaveUp)
	}
	if !found {
		fmt.Fprintln(out, "None.")
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
