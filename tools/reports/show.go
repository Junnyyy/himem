package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top"
	"github.com/Junnyyy/himem/internal/words"
)

const (
	around = 15 * time.Minute
	stamp  = "2 Jan 15:04:05"
)

func show(out io.Writer, store, name, when string) error {
	r, err := load(store, name)
	if err != nil {
		return err
	}
	if when != "" {
		return timeline(out, entries(r), r.Made, when)
	}
	overview(out, r)
	longestWaits(out, entries(r))
	return nil
}

func load(store, name string) (Report, error) {
	var r Report
	if strings.ContainsAny(name, `/\`) {
		return r, errors.New("give the name of a saved report, not a path")
	}
	data, err := os.ReadFile(filepath.Join(store, strings.TrimSuffix(name, ".json")+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return r, fmt.Errorf("there is no saved report with that name in %s", store)
	}
	if err != nil {
		return r, err
	}
	if json.Unmarshal(data, &r) != nil {
		return r, errors.New("the saved report is damaged. Add the tester's file again")
	}
	return r, nil
}

// entry is a command that ended, or one that had not when the report was made.
type entry struct {
	state.Run
	open bool
}

// entries adds what RUNS lacks. A command that still waits is often what the tester asks about,
// and one that still runs can hold the memory.
func entries(r Report) (all []entry) {
	for _, run := range r.Runs {
		all = append(all, entry{run, false})
	}
	if r.State == nil {
		return all
	}
	for _, j := range r.State.Jobs {
		run := state.Run{Command: j.Command, Submitted: j.Submitted, Reason: j.Decision.Reason, Estimate: j.Estimate, Slowed: j.Slowed}
		if j.Waiting() {
			run.Wait, run.Stopped = r.State.Updated.Sub(j.Submitted), true
		} else {
			run.Wait, run.Duration, run.Peak = j.Started.Sub(j.Submitted), r.State.Updated.Sub(j.Started), j.Highest
			run.Unscheduled = j.Estimate.Memory == 0 && !j.Decision.Start
		}
		all = append(all, entry{run, true})
	}
	return all
}

func (e entry) expected() string {
	if e.Unscheduled {
		return "not scheduled by himem"
	}
	return "expected " + gb(e.Estimate.Memory) + " GB"
}

func why(r sched.Reason) string { return cmp.Or(words.Why(r), "The reason is not known.") }

func overview(out io.Writer, r Report) {
	unknown := func(s string) string { return cmp.Or(s, "unknown") }
	fmt.Fprintf(out, "himem %s on %s, %d cores, %g GB, macOS %s. Report made %s.\n",
		unknown(r.Himem), unknown(r.Mac), r.Cores, r.GB, unknown(r.MacOS), r.Made.Format("2 Jan 2006 15:04"))
	fmt.Fprintln(out, "\nSUMMARY")
	if len(r.Runs) == 0 {
		fmt.Fprintln(out, "The report holds no commands.")
	} else {
		top.Digest(out, r.Runs, r.Himem)
	}
	if r.Damaged > 0 {
		fmt.Fprintf(out, "Damaged lines in the report: %d\n", r.Damaged)
	}
	if len(r.Failed) > 0 {
		fmt.Fprintf(out, "\nFAILED CHECKS\n%s\n", strings.Join(r.Failed, "\n"))
	}
	fmt.Fprintln(out, "\nWHEN THE REPORT WAS MADE")
	atReport(out, r.State, r.Made)
}

func atReport(out io.Writer, s *state.State, made time.Time) {
	switch {
	case s == nil:
		fmt.Fprintln(out, "The report does not say what ran.")
		return
	case len(s.Jobs) == 0:
		fmt.Fprintln(out, "Nothing ran or waited.")
	case made.Sub(s.Updated) > 90*time.Second:
		fmt.Fprintf(out, "himem last wrote this at %s. It may have changed since, or himem had stopped.\n", s.Updated.Format(stamp))
	}
	for _, j := range s.Jobs {
		if j.Waiting() {
			fmt.Fprintf(out, "waiting since %s  %s. %s\n", j.Submitted.Format(stamp), j.Command, why(j.Decision.Reason))
		} else {
			fmt.Fprintf(out, "running since %s  %s\n", j.Started.Format(stamp), j.Command)
		}
	}
}

func longestWaits(out io.Writer, runs []entry) {
	var waits []entry
	for _, r := range runs {
		if !r.Submitted.IsZero() && r.Wait >= time.Second {
			waits = append(waits, r)
		}
	}
	slices.SortStableFunc(waits, func(a, b entry) int { return cmp.Compare(b.Wait, a.Wait) })
	fmt.Fprintln(out, "\nLONGEST WAITS")
	if len(waits) == 0 {
		fmt.Fprintln(out, "No command waited for 1 s or more.")
	}
	for _, w := range waits[:min(5, len(waits))] {
		verb := "waited"
		if w.open && w.Stopped {
			verb = "still waited after"
		}
		fmt.Fprintf(out, "%s  %s %s %s. %s\n", w.Submitted.Format(stamp), w.Command, verb, length(w.Wait), why(w.Reason))
		during := ranBetween(runs, w.Submitted, w.Submitted.Add(w.Wait))
		if len(during) == 0 {
			fmt.Fprintln(out, "  No command in the report ran meanwhile.")
		}
		for _, r := range during {
			fmt.Fprintf(out, "  meanwhile: %s, %s, highest %s GB\n", r.Command, r.expected(), gb(r.Peak))
		}
	}
}

func ranBetween(runs []entry, from, to time.Time) (ran []entry) {
	for _, r := range runs {
		start := r.Submitted.Add(r.Wait)
		if !r.Submitted.IsZero() && !r.Stopped && start.Before(to) && start.Add(r.Duration).After(from) {
			ran = append(ran, r)
		}
	}
	return ran
}

func timeline(out io.Writer, runs []entry, made time.Time, when string) error {
	at, err := moment(when, made)
	if err != nil {
		return err
	}
	var near []entry
	for _, run := range runs {
		end := run.Submitted.Add(run.Wait + run.Duration)
		if !run.Submitted.IsZero() && !run.Submitted.After(at.Add(around)) && !end.Before(at.Add(-around)) {
			near = append(near, run)
		}
	}
	slices.SortStableFunc(near, func(a, b entry) int { return a.Submitted.Compare(b.Submitted) })
	if len(near) == 0 {
		fmt.Fprintf(out, "No command in the report waited or ran within 15 minutes of %s.\n", at.Format("2 Jan 2006 15:04"))
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SUBMITTED\tWAITED\tRAN\tEXIT\tEXPECTED GB\tHIGHEST GB\tLOWEST FREE GB\tSWAP GB\tPRESSURE\tTHERMAL\tSLOWED\tREASON\tCOMMAND")
	for _, e := range near {
		fmt.Fprintln(w, strings.Join(e.row(), "\t"))
	}
	return w.Flush()
}

// row has a dash for each value that himem did not record.
func (e entry) row() []string {
	expected, ran, exit, peak, free, swap := gb(e.Estimate.Memory), length(e.Duration), fmt.Sprint(e.Exit), gb(e.Peak), gb(e.LowestFree), gb(e.SwapOut)
	pressure, thermal, slowed, reason := pressures[e.Pressure], thermals[e.Thermal], "no", string(e.Reason)
	if e.Unscheduled {
		expected = "unscheduled"
	}
	if e.Stopped {
		ran, exit, peak, free, swap = "never", "-", "-", "-", "-"
	}
	if e.open {
		exit, free, swap, pressure, thermal = "-", "-", "-", "", ""
		if ran += " so far"; e.Stopped {
			ran = "not yet"
		}
	}
	if e.Exit < 0 {
		exit = "-"
	}
	if e.Slowed {
		slowed = "yes"
	}
	if words.Why(e.Reason) == "" {
		reason = "-"
	}
	return []string{e.Submitted.Format(stamp), length(e.Wait), ran, exit, expected, peak, free, swap,
		cmp.Or(pressure, "-"), cmp.Or(thermal, "-"), slowed, reason, e.Command}
}

func moment(when string, made time.Time) (time.Time, error) {
	t, err := time.Parse("2 Jan 15:04", when)
	if err != nil {
		return t, errors.New(`give the time as "29 Dec 15:00"`)
	}
	for year := made.Year(); ; year-- {
		at := time.Date(year, t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.UTC)
		if at.Day() == t.Day() && !at.After(made.Add(24*time.Hour)) {
			return at, nil
		}
	}
}

var (
	pressures = map[uint32]string{mac.PressureNormal: "normal", mac.PressureWarning: "warning", mac.PressureCritical: "critical"}
	thermals  = map[uint64]string{
		mac.ThermalNominal: "nominal", mac.ThermalModerate: "moderate", mac.ThermalHeavy: "heavy",
		mac.ThermalTrapping: "trapping", mac.ThermalSleeping: "sleeping",
	}
)

func length(d time.Duration) string { return d.Round(time.Second).String() }

func gb(b sched.Bytes) string { return fmt.Sprintf("%.1f", float64(b)/float64(sched.GiB)) }
