package main

import (
	"cmp"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

var leftByApps = supply{{afternoon, 9 * sched.GiB}, {afternoon.Add(10 * time.Minute), 7 * sched.GiB}, {afternoon.Add(20 * time.Minute), 10 * sched.GiB}}

func logOfABusyDay(t *testing.T) []state.Run {
	t.Helper()
	const agents, rounds = 5, 12
	kinds := []struct {
		command string
		peak    sched.Bytes
		cores   float64
		ran     time.Duration
	}{
		{"cargo test", 5 * sched.GiB, 3, 80 * time.Second},
		{"cargo test", 200 * sched.MiB, 1, 3 * time.Second},
		{"npm run build", 2 * sched.GiB, 2, 30 * time.Second},
	}
	w := workload{machine: sched.Machine{CPUs: testerMac.CPUs, RAM: testerMac.RAM}, edge: sched.GiB, before: sched.NewHistory()}
	for i := range agents * rounds {
		k := kinds[(i+i/agents)%len(kinds)]
		run := task{after: i - agents, gap: 5 * time.Second, entry: entry{Run: state.Run{
			Command: k.command, Family: k.command, Agent: state.NoAgent, Submitted: afternoon.Add(time.Duration(i) * time.Second),
			Run: sched.Run{Peak: k.peak, Cores: k.cores, Duration: k.ran + time.Duration(i)*time.Millisecond, Clean: true},
		}}}
		run.keys = sched.KeysOf(false, fmt.Sprint(k.command, k.peak), k.command)
		w.tasks = append(w.tasks, run)
	}
	for i := range agents {
		w.tasks[i].after = -1
	}

	rows := map[int]*state.Run{}
	watch := func(s sched.Snapshot) []sched.Decision {
		free, pressure := s.Machine.Free, uint32(mac.PressureNormal)
		if free < w.edge {
			free, pressure = 100*sched.MiB, mac.PressureWarning
		}
		plan := sched.Decide(s)
		for _, j := range s.Jobs {
			starts := slices.ContainsFunc(plan, func(d sched.Decision) bool { return d.PID == j.PID && d.Start })
			if starts {
				row := w.tasks[j.PID-1].Run
				row.Submitted, row.Wait, row.Estimate = j.Submitted, s.Now.Sub(j.Submitted), j.Estimate
				row.Free, row.LowestFree = free, free
				rows[j.PID] = &row
			}
			if row := rows[j.PID]; row != nil {
				row.LowestFree, row.Pressure = min(row.LowestFree, free), max(row.Pressure, pressure)
			}
		}
		return plan
	}
	if o := w.replay(leftByApps, assumedShapes[0], watch, 0); o.finished != len(w.tasks) {
		t.Fatal("only", o.finished, "commands ended")
	}
	var log []state.Run
	for _, row := range rows {
		log = append(log, *row)
	}
	slices.SortFunc(log, func(a, b state.Run) int {
		return cmp.Compare(a.Submitted.Add(a.Wait+a.Duration).UnixNano(), b.Submitted.Add(b.Wait+b.Duration).UnixNano())
	})
	if last := log[len(log)-1].Estimate; last.Times[0] == 0 {
		t.Fatal("himem learned nothing", last)
	}
	return log
}

type replayed map[string][]float64

func tables(t *testing.T, out string) (all []replayed) {
	t.Helper()
	ranges, gaps := regexp.MustCompile(` \([^)]* to [^)]*\)`), regexp.MustCompile(` {2,}`)
	for _, text := range strings.Split(out, "ONE AT A TIME\n")[1:] {
		table := replayed{}
		text, _, _ = strings.Cut(text, "\n\n")
		for line := range strings.Lines(text) {
			cells := gaps.Split(strings.TrimSpace(ranges.ReplaceAllString(line, "")), -1)
			for _, cell := range cells[1:] {
				v, err := strconv.ParseFloat(cell, 64)
				if err != nil {
					t.Fatal(err)
				}
				table[cells[0]] = append(table[cells[0]], v)
			}
		}
		all = append(all, table)
	}
	return all
}

const logged, thisCode, unlimited, single = 0, 1, 2, 3

func TestReplayRepeatsWhatHimemDid(t *testing.T) {
	runs := logOfABusyDay(t)
	_, _, store, name := added(t, reportText(t, made, nil, "", runs...))
	out := shown(t, store, name, "replay")
	if want := fmt.Sprintf("expects as much memory as the log says: %d.", len(runs)); !strings.Contains(out, want) {
		t.Errorf("no %q in\n%s", want, out)
	}
	for _, word := range []string{"cargo", "npm", "29 Dec", "15:0"} {
		if strings.Contains(out, word) {
			t.Errorf("more than totals: %q in\n%s", word, out)
		}
	}
	all := tables(t, out)
	if len(all) != len(assumedShapes) {
		t.Fatal(out)
	}
	wait := all[0]["total wait, min"]
	if wait[logged] < 10 || wait[thisCode] < 0.85*wait[logged] || wait[thisCode] > 1.15*wait[logged] {
		t.Errorf("waits: %v in\n%s", wait, out)
	}
	for i, table := range all {
		wait, over := table["total wait, min"], table["over RAM because runs overlapped, GB-s"]
		if wait[unlimited] != 0 || over[unlimited] < 100 || over[unlimited] < 3*over[thisCode] {
			t.Errorf("no limit in table %d: waits %v, over RAM %v", i, wait, over)
		}
		if over[single] != 0 || wait[single] < 1.1*wait[thisCode] {
			t.Errorf("one at a time in table %d: waits %v, over RAM %v", i, wait, over)
		}
	}
}

func TestReplayFollowsTheLoggedGrowth(t *testing.T) {
	compared := func(runs []state.Run) (even, late []float64) {
		_, _, store, name := added(t, reportText(t, made, nil, "", runs...))
		all := tables(t, shown(t, store, name, "replay"))
		const over = "over RAM because runs overlapped, GB-s"
		return all[0][over], all[1][over]
	}
	runs := logOfABusyDay(t)
	if even, late := compared(runs); slices.Equal(even, late) {
		t.Error("the assumed shapes make no difference:", even)
	}
	for i, r := range runs {
		runs[i].Growth = []state.Growth{{After: time.Second, Highest: r.Peak / 3}, {After: r.Duration / 2, Highest: r.Peak}}
	}
	if even, late := compared(runs); !slices.Equal(even, late) || even[unlimited] == 0 {
		t.Error("the replay assumes a shape for runs whose growth it knows:", even, late)
	}
}

func TestReplayCountsWhatAClaimHoldsBackInVain(t *testing.T) {
	now := afternoon
	w := workload{machine: sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}, edge: sched.GiB, before: sched.NewHistory()}
	for i, k := range []struct{ expected, peak sched.Bytes }{{8 * sched.GiB, sched.GiB}, {4 * sched.GiB, 4 * sched.GiB}} {
		keys := sched.KeysOf(false, fmt.Sprint(i), fmt.Sprint(i))
		w.before.Learn(keys, sched.Run{Peak: k.expected, Cores: 2, Duration: 100 * time.Second, Clean: true}, w.machine, now)
		w.tasks = append(w.tasks, task{keys: keys, after: -1, entry: entry{Run: state.Run{
			Agent: fmt.Sprint(i), Submitted: now.Add(time.Duration(i) * time.Second),
			Run: sched.Run{Peak: k.peak, Cores: 2, Duration: 100 * time.Second, Clean: true},
		}}})
	}
	o := w.replay(supply{{now, 10 * sched.GiB}}, assumedShapes[0], sched.Decide, 0)
	if want := 7.0 * 99; o.waits[1] != 99*time.Second || o.unusedGBSeconds < 0.98*want || o.unusedGBSeconds > 1.02*want {
		t.Errorf("the second command waited %s while %.0f GB-s were held back in vain, want 1m39s and %.0f", o.waits[1], o.unusedGBSeconds, want)
	}
	if o := w.replay(supply{{now, 10 * sched.GiB}}, assumedShapes[0], noLimit, 0); o.unusedGBSeconds != 0 {
		t.Error("nothing waits, but it counts", o.unusedGBSeconds)
	}
}

func TestReplayFindsWhatAppsLeft(t *testing.T) {
	runs := logOfABusyDay(t)
	w, err := workloadOf(Report{Cores: testerMac.CPUs, GB: 16, Runs: runs})
	if err != nil {
		t.Fatal(err)
	}
	s, busy := w.supply(assumedShapes[0]), 0
	for _, r := range runs {
		at := r.Submitted.Add(r.Wait)
		if got, want := s.at(at), leftByApps.at(at); got < want-sched.GiB/2 || got > want+sched.GiB/2 {
			t.Errorf("%s GB at %s, want %s", gb(got), at.Format(stamp), gb(want))
		}
		if w.held(assumedShapes[0], at) > 2*sched.GiB {
			busy++
		}
	}
	if busy < 10 {
		t.Error("commands held memory at only", busy, "starts")
	}
}

func TestReplayTellsABolderPolicyApart(t *testing.T) {
	_, _, store, name := added(t, reportText(t, made, nil, "", logOfABusyDay(t)...))
	r, err := load(store, name)
	if err != nil {
		t.Fatal(err)
	}
	w, err := workloadOf(r)
	if err != nil {
		t.Fatal(err)
	}
	bolder := func(s sched.Snapshot) []sched.Decision {
		s.Machine.Free += 4 * sched.GiB
		return sched.Decide(s)
	}
	for _, sh := range assumedShapes {
		s := w.supply(sh)
		now, then := w.replay(s, sh, sched.Decide, 0), w.replay(s, sh, bolder, 0)
		if a, b := minutes(w.waitsOf(now, everything)), minutes(w.waitsOf(then, everything)); b > 0.8*a {
			t.Errorf("%s: it waits %.1f min, and himem %.1f", sh.name, b, a)
		}
		if then.overlapped.gbSeconds <= now.overlapped.gbSeconds {
			t.Errorf("%s: it is over RAM for %.1f GB-s, and himem for %.1f", sh.name, then.overlapped.gbSeconds, now.overlapped.gbSeconds)
		}
	}
}

func TestReplayKnowsWhatALogNoLongerHolds(t *testing.T) {
	runs := logOfABusyDay(t)
	late := runs[len(runs)/2:]
	_, _, store, name := added(t, reportText(t, made, nil, "", late...))
	if out, want := shown(t, store, name, "replay"), fmt.Sprintf("expects as much memory as the log says: %d.", len(late)); !strings.Contains(out, want) {
		t.Errorf("no %q in\n%s", want, out)
	}
}

func TestReplayEndsWithAPolicyThatStartsNothing(t *testing.T) {
	w, err := workloadOf(Report{Cores: 10, GB: 16, Runs: logOfABusyDay(t)})
	if err != nil {
		t.Fatal(err)
	}
	never := func(sched.Snapshot) []sched.Decision { return nil }
	o := w.replay(w.supply(assumedShapes[0]), assumedShapes[0], never, 0)
	if waits := w.waitsOf(o, everything); o.finished != 0 || waits[len(waits)-1] < longest {
		t.Error("ended", o.finished, "longest wait", waits[len(waits)-1])
	}
}

func TestReplayCoversCancelledAndUnfinishedCommands(t *testing.T) {
	runs := logOfABusyDay(t)
	cancelled := state.Run{Command: "make", Family: "make", Agent: state.NoAgent, Submitted: runs[20].Submitted, Wait: 20 * time.Second, Stopped: true}
	updated := afternoon.Add(time.Hour)
	now := &state.State{
		Version: state.Version, Updated: updated, Machine: sched.Machine{CPUs: 10, RAM: 16 * sched.GiB},
		Jobs: []state.Job{
			{Command: "go build", Agent: state.NoAgent, Job: sched.Job{Submitted: updated.Add(-time.Minute), Started: updated.Add(-time.Minute), Highest: sched.GiB}},
			{Command: "go vet", Agent: state.NoAgent, Job: sched.Job{Submitted: updated.Add(-time.Minute)}},
		},
	}
	_, _, store, name := added(t, reportText(t, made, now, "", append(runs, cancelled)...))
	out := shown(t, store, name, "replay")
	if want := fmt.Sprintf("Commands that ran: %d. Cancelled while they waited: 1. Left out, because they still waited or have no time: 1.", len(runs)+1); !strings.Contains(out, want) {
		t.Errorf("no %q in\n%s", want, out)
	}
	if ended := tables(t, out)[0]["commands that ended"]; ended[thisCode] != float64(len(runs)+2) {
		t.Error("ended:", ended)
	}
}

func TestReplayLearnsNothingFromLostCommands(t *testing.T) {
	runs := logOfABusyDay(t)
	lost := &state.Lost{Seen: runs[20].Submitted, Booted: runs[20].Submitted.Add(time.Minute)}
	ran := state.Run{Command: "make", Family: "make", Submitted: runs[20].Submitted, Exit: -1, Incomplete: true, Lost: lost, Run: sched.Run{Peak: 8 * sched.GiB, Duration: time.Minute}}
	waited := state.Run{Command: "make", Family: "make", Submitted: runs[20].Submitted, Exit: -1, Stopped: true, Lost: lost, Wait: time.Minute}
	w, err := workloadOf(Report{Cores: 10, GB: 16, Runs: append(runs, ran, waited)})
	if err != nil {
		t.Fatal(err)
	}
	if w.leftOut != 1 || len(w.tasks) != len(runs)+1 {
		t.Errorf("left out %d and kept %d, want only the one that waited left out", w.leftOut, len(w.tasks)-len(runs))
	}
	w.tasks = slices.DeleteFunc(w.tasks, func(t task) bool { return t.Command != "make" })
	again := w.tasks[0]
	again.Submitted, again.Lost, again.unfinished, again.after, again.gap = again.ended(), nil, false, 0, time.Second
	w.tasks = append(w.tasks, again)
	w.tasks[0].after = -1
	w.replay(nil, assumedShapes[0], func(s sched.Snapshot) []sched.Decision {
		for _, j := range s.Jobs {
			if j.Estimate.Memory > 4*sched.GiB {
				t.Errorf("a run without an end taught the replay to expect %s GB", gb(j.Estimate.Memory))
			}
		}
		return noLimit(s)
	}, 0)
}

func TestReplayFollowsEachSession(t *testing.T) {
	ran := func(session string, from, until time.Duration) task {
		return task{entry: entry{Run: state.Run{Agent: "claude", Session: session, Submitted: afternoon.Add(from), Run: sched.Run{Duration: until - from}}}}
	}
	for name, c := range map[string]struct {
		mine, other string
		after       int
	}{
		"the log names the sessions":        {"1/1", "2/1", 0},
		"an older log knows only the agent": {"", "", 1},
	} {
		w := workload{tasks: []task{ran(c.mine, 0, 100*time.Second), ran(c.other, 10*time.Second, 103*time.Second), ran(c.mine, 105*time.Second, 110*time.Second)}}
		w.chain()
		if got := w.tasks[2].after; got != c.after {
			t.Errorf("%s: the last command follows command %d, want %d", name, got, c.after)
		}
	}
}

func TestReplayNeedsMemoryReadings(t *testing.T) {
	_, _, store, name := added(t, reportText(t, made, nil, "", at(0, "make", 0, time.Minute)))
	err := show(io.Discard, store, name, "replay")
	if err == nil || !strings.Contains(err.Error(), "readings of free memory") || words.Denial.MatchString(err.Error()) {
		t.Error(err)
	}
}
