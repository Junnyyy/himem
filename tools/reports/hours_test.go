package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func hoursOf(t *testing.T, now *state.State, runs ...state.Run) string {
	t.Helper()
	_, _, store, name := added(t, reportText(t, made, now, "", runs...))
	return shown(t, store, name, "hours")
}

func wantRows(t *testing.T, got string, rows ...string) {
	t.Helper()
	squeezed := "\n"
	for line := range strings.Lines(got) {
		squeezed += strings.Join(strings.Fields(line), " ") + "\n"
	}
	for _, row := range rows {
		if strings.Count(squeezed, "\n"+row+"\n") != 1 {
			t.Errorf("want one row %q in\n%s", row, got)
		}
	}
}

func built(version string, r state.Run) state.Run {
	r.Build = version
	return r
}

func stoppedWhileWaiting(r state.Run) state.Run {
	r.Stopped, r.Duration, r.Peak = true, 0, 0
	return r
}

func TestHoursTellVersionsAndHoursApart(t *testing.T) {
	small := built("v0.1.0", at(0, "cargo test", 5*time.Minute, time.Minute))
	small.Peak = sched.GiB / 2
	late := built("v0.2.0", at(time.Hour, "cargo test", 0, 2*time.Minute))
	late.Pressure, late.Free, late.LowestFree = mac.PressureCritical, 3*sched.GiB, sched.GiB
	late.SwapOut, late.HighestCompressorShare = 2*sched.GiB, 61
	got := hoursOf(t, nil, small,
		built("v0.1.0", at(time.Minute, "cargo test", 2*time.Minute, time.Minute)),
		stoppedWhileWaiting(built("v0.1.0", at(59*time.Minute, "cargo test", 10*time.Minute, 0))),
		late)
	wantRows(t, got,
		"29 Dec 2026 15h 3 2m0s 3 5m0s 10m0s 1 1 - - - - -",
		"29 Dec 2026 16h 1 2m0s 0 - - 0 0 1 1 1.0 2.0 61",
		"v0.1.0 3 2m0s 3 5m0s 10m0s 1 1 - - - - -",
		"v0.2.0 1 2m0s 0 - - 0 0 1 1 1.0 2.0 61")
}

func TestHoursKeepYearsApart(t *testing.T) {
	old := at(0, "cargo test", 0, time.Minute)
	old.Submitted = old.Submitted.AddDate(-1, 0, 0)
	wantRows(t, hoursOf(t, nil, old, at(0, "cargo test", 0, time.Minute)),
		"29 Dec 2025 15h 1 1m0s 0 - - 0 0 - - - - -",
		"29 Dec 2026 15h 1 1m0s 0 - - 0 0 - - - - -")
}

func TestHoursShowMissingReadingsAsUnknown(t *testing.T) {
	blank := built("v0.1.0", at(0, "cargo test", 2*time.Minute, time.Minute))
	blank.Peak = 0
	partly := built("v0.2.0", at(0, "cargo test", 2*time.Minute, time.Minute))
	partly.Peak, partly.Incomplete = sched.GiB/2, true
	partly.SwapOut, partly.HighestCompressorShare = 2*sched.GiB, 61
	undated := built("v0.3.0", at(0, "cargo test", 0, time.Minute))
	undated.Submitted = time.Time{}
	got := hoursOf(t, nil, blank, partly, undated)
	wantRows(t, got,
		"v0.1.0 1 1m0s 1 2m0s 2m0s 0 - - - - - -",
		"v0.2.0 1 1m0s 1 2m0s 2m0s 0 - - - - 2.0 61",
		"v0.3.0 1 1m0s 0 - - 0 0 - - - - -",
		"Commands without a time, left out above: 1")
}

func TestHoursCountWhatWaitedDuringALongRun(t *testing.T) {
	got := hoursOf(t, nil,
		at(0, "make", time.Minute, 20*time.Minute),
		at(10*time.Minute, "cargo test", 5*time.Minute, time.Minute),
		stoppedWhileWaiting(at(16*time.Minute, "cargo test", 10*time.Minute, 0)),
		at(time.Hour, "cargo test", time.Minute, 20*time.Minute-time.Second))
	_, got, _ = strings.Cut(got, "\nRUNS OF 20m0s OR MORE\n")
	want := "29 Dec 2026 15:01  ran 20m0s, highest 6.0 GB. Commands that waited meanwhile: 2, for 10m0s in all. Stopped before they started: 1.\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func stillRunning(started, updated time.Time) *state.State {
	return &state.State{Version: state.Version, Updated: updated, Machine: sched.Machine{CPUs: 8, RAM: 16 * sched.GiB},
		Jobs: []state.Job{{Command: "make", Job: sched.Job{
			Submitted: started.Add(-2 * time.Minute), Started: started, Highest: sched.GiB / 2, Estimate: sched.Estimate{Memory: 4 * sched.GiB},
		}}}}
}

func TestHoursSayThatACommandStillRuns(t *testing.T) {
	got := hoursOf(t, stillRunning(afternoon, afternoon.Add(30*time.Minute)))
	wantRows(t, got, "not finished 1 30m0s 1 2m0s 2m0s 0 - - - - - -")
	if !strings.Contains(got, "ran 30m0s, highest 0.5 GB so far.") {
		t.Error(got)
	}
}

func TestHoursLeaveOutAnImpossibleRunTime(t *testing.T) {
	got := hoursOf(t, stillRunning(afternoon, afternoon.Add(-10*time.Minute)), built("v0.1.0", at(0, "cargo test", 0, 2*time.Minute)))
	wantRows(t, got, "29 Dec 2026 15h 1 2m0s 0 - - 0 0 - - - - -")
	if !strings.Contains(got, "left out of the sums: 1") || strings.Contains(got, "-8m") || strings.Contains(got, "-10m") {
		t.Error(got)
	}
}

func TestHoursNameNoCommand(t *testing.T) {
	waited := at(0, "make secretproject", 10*time.Minute, time.Hour)
	got := hoursOf(t, nil, waited, stoppedWhileWaiting(at(20*time.Minute, "cargo test", time.Minute, 0)))
	for _, name := range []string{"make", "cargo", "secretproject", "word1"} {
		if strings.Contains(got, name) {
			t.Errorf("%q is in\n%s", name, got)
		}
	}

	var out strings.Builder
	damaged := Report{Runs: []state.Run{built("v0.1.0\n/Users/someone", at(0, "make", 0, time.Minute))}}
	if err := hours(&out, damaged); err != nil || strings.Contains(out.String(), "someone") {
		t.Error(err, out.String())
	}
}
