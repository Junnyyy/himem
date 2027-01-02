package top

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

func Report(out io.Writer, m Mac, dir, home, checks string) error {
	var b bytes.Buffer
	now := time.Now()
	fmt.Fprintf(&b, "himem report, %s\n", now.Format("2 January 2006, 15:04"))
	fmt.Fprintf(&b, "himem %s on %s\n", state.Build(), m)
	b.WriteString(m.started() + "\n\n")
	b.WriteString("It holds the first words of each command, which can name projects and scripts.\n" +
		"A secret that someone typed as a plain word is among them, so read the commands before you send this.\n" +
		"It holds no flags, no URLs, no output, and no folder that a command ran in.\n")

	// The daemon logs a command before it drops it from the state, so reading in this order misses none.
	s, stateErr := observe(dir)
	runs, lines, bad, err := history(dir)
	lost := takeLost(&s, runs, m.Booted, caller.DaemonRuns(dir))
	for _, r := range lost {
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		runs, lines = append(runs, r), append(lines, line)
	}
	b.WriteString("\nSUMMARY\n")
	switch {
	case err != nil:
		b.WriteString(err.Error() + "\n")
	case len(runs) == 0:
		b.WriteString("himem has not seen a command end yet.\n")
	default:
		Digest(&b, runs, state.Build())
	}
	if bad > 0 {
		fmt.Fprintf(&b, "Lines of runs.jsonl that are damaged: %d\n", bad)
	}

	b.WriteString("\nINSTALLATION\n" + strings.TrimRight(checks, "\n") + "\n")

	b.WriteString("\nSTATE\n")
	if stateErr != nil {
		b.WriteString(stateErr.Error() + "\n")
	} else {
		for i := range s.Jobs {
			s.Jobs[i].Folder, s.Jobs[i].Keys = "", sched.Keys{}
		}
		for i := range s.Recent {
			s.Recent[i].Folder = ""
		}
		data, err := json.Marshal(s)
		if err != nil {
			return err
		}
		b.Write(append(data, '\n'))
	}

	b.WriteString("\nRUNS, in the order in which they ended. Durations are in nanoseconds and memory is in bytes.\n")
	for _, line := range lines {
		b.Write(append(line, '\n'))
	}

	text := b.Bytes()
	if home != "" {
		text = regexp.MustCompile(regexp.QuoteMeta(home)+`\b`).ReplaceAll(text, []byte("~"))
	}
	_, err = out.Write(text)
	return err
}

func Digest(b io.Writer, runs []state.Run, build string) {
	summary(b, runs, build)
	fmt.Fprint(b, "\nCOMMANDS, longest total time first\n")
	commands(b, runs)
}

type Mac struct {
	Model, System string
	CPUs          int
	RAM           sched.Bytes
	Booted        time.Time
}

func ThisMac() (m Mac) {
	m.Model, _ = unix.Sysctl("hw.model")
	m.System, _ = unix.Sysctl("kern.osproductversion")
	m.CPUs, m.RAM, _ = mac.Capacity()
	m.Booted, _ = mac.Booted()
	return m
}

func (m Mac) String() string {
	return fmt.Sprintf("%s, %d cores, %s GB, macOS %s", m.Model, m.CPUs, gb(m.RAM), m.System)
}

const (
	StartedLine   = "This Mac last started on "
	StartedLayout = "2 January 2006, 15:04 -0700"
)

func (m Mac) started() string {
	if m.Booted.IsZero() {
		return "It is not known when this Mac last started."
	}
	return StartedLine + m.Booted.Format(StartedLayout)
}

// takeLost moves the jobs that the next daemon would log as lost out of the state.
func takeLost(s *state.State, runs []state.Run, booted time.Time, daemonRuns bool) (lost []state.Run) {
	logged := map[state.RunID]bool{}
	for _, r := range runs {
		logged[r.ID()] = true
	}
	s.Jobs = slices.DeleteFunc(s.Jobs, func(j state.Job) bool {
		run := s.Lose(j, booted)
		if daemonRuns && !run.Lost.Restarted() || !processEnded(j) {
			return false
		}
		if !logged[run.ID()] {
			lost = append(lost, run)
		}
		return true
	})
	return lost
}

func history(dir string) (runs []state.Run, lines [][]byte, bad int, err error) {
	data, err := os.ReadFile(filepath.Join(dir, "runs.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, 0, nil
	}
	if err != nil {
		return nil, nil, 0, errors.New("~/.himem/runs.jsonl exists but cannot be read.")
	}
	for line := range bytes.Lines(data) {
		var r state.Run
		if json.Unmarshal(line, &r) != nil || r.Command == "" {
			bad++
			continue
		}
		runs, lines = append(runs, r), append(lines, bytes.TrimSpace(line))
	}
	return runs, lines, bad, nil
}

func queued(r state.Run) bool { return r.Wait >= time.Second }

func summary(b io.Writer, runs []state.Run, build string) {
	count := func(is func(state.Run) bool) (n int) {
		for _, r := range runs {
			if is(r) {
				n++
			}
		}
		return n
	}
	var first, last time.Time
	for _, r := range runs {
		if at := r.Submitted; !at.IsZero() {
			if first.IsZero() || at.Before(first) {
				first = at
			}
			if at.After(last) {
				last = at
			}
		}
	}
	fmt.Fprintf(b, "%d commands, %s to %s\n", len(runs), first.Format("2 Jan 15:04"), last.Format("2 Jan 15:04"))

	var waits []time.Duration
	reasons, starts := map[sched.Reason]int{}, map[sched.Reason]int{}
	scheduled := 0
	for _, r := range runs {
		if queued(r) {
			waits = append(waits, r.Wait)
			reasons[r.Reason]++
		}
		if !r.Stopped && !r.Unscheduled {
			scheduled++
			starts[r.StartReason]++
		}
	}
	fmt.Fprintf(b, "%d waited for 1 s or more", len(waits))
	if len(waits) > 0 {
		fmt.Fprintf(b, ": median %s, longest %s", span(median(waits)), span(slices.Max(waits)))
	}
	fmt.Fprintln(b)
	tally(b, reasons, words.Why)
	if scheduled > 0 {
		fmt.Fprintf(b, "himem started %d:\n", scheduled)
		tally(b, starts, words.Started)
	}

	lostRuns(b, runs)

	fmt.Fprintln(b, "How many of the commands:")
	for _, line := range []struct {
		what string
		is   func(state.Run) bool
	}{
		{"stopped by the agent or by a person while they waited", func(r state.Run) bool { return r.Stopped && r.Lost == nil }},
		{"were lost: himem did not see them end", func(r state.Run) bool { return r.Lost != nil }},
		{"second copies of a command that was still waiting", func(r state.Run) bool { return r.Copy }},
		{"seen by himem, but ran unscheduled", func(r state.Run) bool { return r.Unscheduled }},
		{"ended with an error or a crash, or were killed", func(r state.Run) bool { return !r.Stopped && r.Exit > 0 && !state.ToldToEnd(r.Exit) }},
		{"were told to end, as a server is", func(r state.Run) bool { return !r.Stopped && state.ToldToEnd(r.Exit) }},
		{"started with less room than himem expected them to need", startedShort},
		{"met a memory warning of macOS", func(r state.Run) bool { return r.Pressure >= mac.PressureWarning }},
		{"met critical memory pressure", func(r state.Run) bool { return r.Pressure >= mac.PressureCritical }},
		{"met a hot Mac (thermal level heavy or higher)", func(r state.Run) bool { return r.Thermal >= mac.ThermalHeavy }},
		{"ran while macOS wrote 256 MB or more to swap", func(r state.Run) bool { return r.SwapOut >= 256*sched.MiB }},
		{"were slowed by other work on the processor", func(r state.Run) bool { return r.Slowed }},
		{"used more memory than himem expected", over},
		{"used less than half of the memory that himem expected, and at least 1 GB less", under},
		{"did so while free memory fell for another reason, such as work in Docker", underElsewhere},
		{"were not watched all the time: himem missed samples, restarted, or checked an idle command less often", func(r state.Run) bool { return r.Incomplete }},
		{"logged by another version of himem", func(r state.Run) bool { return r.Build != build }},
	} {
		fmt.Fprintf(b, "  %d: %s\n", count(line.is), line.what)
	}
	fmt.Fprintln(b, "A command that ran while himem did not answer is not counted anywhere. It said so when it started.")
}

func lostRuns(b io.Writer, runs []state.Run) {
	groups := map[int64][]state.Run{}
	for _, r := range runs {
		if r.Lost != nil {
			at := r.Lost.Seen.UnixNano()
			groups[at] = append(groups[at], r)
		}
	}
	if len(groups) == 0 {
		return
	}
	fmt.Fprintln(b, "himem did not see these commands end. Times and memory are from when it last looked:")
	for _, at := range slices.Sorted(maps.Keys(groups)) {
		group := groups[at]
		lost := group[0].Lost
		fmt.Fprintf(b, "  himem last looked at %s. %s\n", lost.Seen.Format("2 Jan 15:04:05"), sinceThen(*lost))
		slices.SortStableFunc(group, func(x, y state.Run) int { return cmp.Compare(y.Peak, x.Peak) })
		for _, r := range group {
			if r.Stopped {
				fmt.Fprintf(b, "    waiting for %s: %s\n", span(r.Wait), words.Name(r.Command))
				continue
			}
			highest := "highest not measured"
			if r.Peak > 0 {
				highest = "highest " + gb(r.Peak) + " GB"
			}
			fmt.Fprintf(b, "    running for %s, %s: %s\n", span(r.Duration), highest, words.Name(r.Command))
		}
	}
}

func sinceThen(l state.Lost) string {
	switch {
	case l.Booted.IsZero():
		return "It is not known whether the Mac restarted after that."
	case l.Restarted():
		return "The Mac then restarted, at " + l.Booted.Format("2 Jan 15:04:05") + ". That can be a crash or a normal restart."
	}
	return "The Mac did not restart, but himem wasn't running when they ended."
}

func tally(b io.Writer, reasons map[sched.Reason]int, text func(sched.Reason) string) {
	for _, r := range slices.SortedFunc(maps.Keys(reasons), func(x, y sched.Reason) int {
		return cmp.Or(reasons[y]-reasons[x], cmp.Compare(x, y))
	}) {
		fmt.Fprintf(b, "  %d: %s\n", reasons[r], cmp.Or(text(r), "The reason is not known."))
	}
}

func startedShort(r state.Run) bool { return r.StartRoom != 0 && r.StartRoom < r.Estimate.Memory }

func hasCompletePeak(r state.Run) bool {
	return !r.Stopped && !r.Unscheduled && !r.Incomplete && r.Peak > 0
}

func over(r state.Run) bool { return hasCompletePeak(r) && r.Peak > r.Estimate.Memory }

func farUnder(estimate, used sched.Bytes) bool {
	return used < estimate/2 && estimate-used >= sched.GiB
}

func under(r state.Run) bool { return hasCompletePeak(r) && farUnder(r.Estimate.Memory, r.Peak) }

func underElsewhere(r state.Run) bool {
	return under(r) && !farUnder(r.Estimate.Memory, r.Peak+r.Elsewhere)
}

func commands(out io.Writer, runs []state.Run) {
	byName := map[string][]state.Run{}
	total := map[string]time.Duration{}
	for _, r := range runs {
		byName[r.Command] = append(byName[r.Command], r)
		total[r.Command] += r.Wait + r.Duration
	}
	names := slices.SortedFunc(maps.Keys(byName), func(x, y string) int {
		return cmp.Or(cmp.Compare(total[y], total[x]), cmp.Compare(x, y))
	})
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TIMES\tWAIT, MEDIAN\tLONGEST\tRUN, MEDIAN\tHIGHEST GB\tMOST OVER ESTIMATE, GB\tMOST UNDER, GB\tFAR UNDER, TIMES\tCOMMAND")
	for _, name := range names {
		var waits, durations []time.Duration
		var peak, mostOver, mostUnder sched.Bytes
		var seen, far int
		for _, r := range byName[name] {
			waits = append(waits, r.Wait)
			if !r.Stopped && r.Lost == nil {
				durations = append(durations, r.Duration)
			}
			peak = max(peak, r.Peak)
			if over(r) {
				mostOver = max(mostOver, r.Peak-r.Estimate.Memory)
			}
			if hasCompletePeak(r) {
				seen++
				mostUnder = max(mostUnder, r.Estimate.Memory-min(r.Peak, r.Estimate.Memory))
			}
			if under(r) {
				far++
			}
		}
		ran := "-"
		if len(durations) > 0 {
			ran = span(median(durations))
		}
		overText, underText, farText := "-", "-", "-"
		if seen > 0 {
			overText, underText, farText = gb(mostOver), gb(mostUnder), strconv.Itoa(far)
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", len(waits), span(median(waits)), span(slices.Max(waits)),
			ran, gb(peak), overText, underText, farText, words.Name(name))
	}
	w.Flush()
}

func median(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	slices.Sort(d)
	return d[len(d)/2]
}
