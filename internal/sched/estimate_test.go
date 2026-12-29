package sched

import (
	"testing"
	"time"
)

var (
	now = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	air = Machine{CPUs: 10, RAM: 16 * GiB, Free: 5 * GiB}
)

const day = 24 * time.Hour

func clean(peak Bytes, d time.Duration) Run {
	return Run{Peak: peak, Cores: 4, Duration: d, Clean: true}
}

func failed(peak Bytes, d time.Duration) Run {
	return Run{Peak: peak, Cores: 4, Duration: d}
}

func record(runs ...Run) (r Record) {
	for _, run := range runs {
		r = r.Add(run, air, now)
	}
	return r
}

// after is the estimate for a peak after n clean runs.
func after(n, peak Bytes) Bytes { return peak + peak/(2*n) }

func TestExpectedMemory(t *testing.T) {
	full, noop := clean(700*MiB, time.Minute), clean(8*MiB, time.Second)
	thin := Run{Peak: 20 * MiB, Elsewhere: 2 * GiB, Duration: time.Minute, Clean: true}
	thinNoApp := thin
	thinNoApp.Elsewhere = 0

	for _, c := range []struct {
		name            string
		command, family Record
		want            Bytes
	}{
		{"unknown command", Record{}, Record{}, 3 * GiB},
		{"highest of the last five runs", record(clean(2*GiB, 0), clean(GiB, 0)), Record{}, after(2, 2*GiB)},
		{"no-op builds leave half of what a full build costs", record(full, noop, noop, noop, noop, noop), Record{}, after(5, 350*MiB)},
		{"a run that ended before any sample", record(clean(0, 0)), Record{}, after(1, 256*MiB)},
		{"a failed run raises", record(clean(GiB, 0), failed(4*GiB, time.Second)), Record{}, after(1, 2*GiB)},
		{"a failed run does not lower", record(clean(GiB, 0), failed(MiB, time.Hour)), Record{}, after(1, GiB)},
		{"a long failed run raises an unknown command", record(failed(4*GiB, time.Minute)), Record{}, after(1, 4*GiB)},
		{"a long failed run does not lower an unknown command", record(failed(MiB, time.Minute)), Record{}, 3 * GiB},
		{"a short failed run says nothing about an unknown command", record(failed(4*GiB, 29*time.Second)), Record{}, 3 * GiB},
		{"new arguments take the family's highest peak", Record{}, record(full, noop, noop), after(3, 700*MiB)},
		{"a family needs three clean runs", Record{}, record(noop, noop, failed(MiB, time.Hour)), 3 * GiB},
		{"a command's own record goes before the family's", record(noop), record(full, full, full), after(1, 8*MiB)},
		{"work done elsewhere counts", record(thin, thin, thin), Record{}, after(3, 2*GiB+20*MiB)},
		{"an app that opened during one run does not", record(thin, thinNoApp), Record{}, after(2, 20*MiB)},
		{"nor does one that opened four runs ago", record(thinNoApp, thin, thin, thin), Record{}, after(4, 2*GiB+20*MiB)},
	} {
		if got := Expect(air, c.command, c.family, now).Memory; got != c.want {
			t.Errorf("%s: %d MiB, want %d MiB", c.name, got/MiB, c.want/MiB)
		}
	}
}

func TestWorkDoneElsewhereStopsAtTheUnknownEstimate(t *testing.T) {
	r := record(Run{Peak: GiB, Elsewhere: 9 * GiB, Clean: true})
	if got := Expect(air, r, Record{}, now).Memory; got != after(1, 3*GiB) {
		t.Errorf("got %d MiB", got/MiB)
	}
	r = record(Run{Peak: 5 * GiB, Elsewhere: 9 * GiB, Clean: true})
	if got := Expect(air, r, Record{}, now).Memory; got != after(1, 5*GiB) {
		t.Errorf("a command above it: got %d MiB", got/MiB)
	}
}

func TestMarginShrinksWithEvidence(t *testing.T) {
	var r Record
	for _, want := range []Bytes{1500, 1250, 1166, 1125, 1100, 1100} {
		r = r.Add(clean(1000, time.Second), air, now)
		if got := Expect(air, r, Record{}, now).Memory; got != want {
			t.Errorf("after %d runs: %d for a peak of 1000, want %d", len(r.Runs), got, want)
		}
	}
}

func TestMostRestsOnAllOfTheThirtyDayPeak(t *testing.T) {
	noop := clean(8*MiB, time.Second)
	e := Expect(air, record(clean(700*MiB, time.Minute), noop, noop, noop, noop, noop), Record{}, now)
	if e.Most != after(5, 700*MiB) {
		t.Errorf("%d MiB", e.Most/MiB)
	}
}

func TestExpectedTimeAndCores(t *testing.T) {
	runs := func(seconds ...int) (r Record) {
		for _, s := range seconds {
			r = r.Add(Run{Peak: GiB, Cores: float64(s), Duration: time.Duration(s) * time.Second, Clean: true}, air, now)
		}
		return r
	}
	if e := Expect(air, runs(900, 5, 6, 7, 6, 5), Record{}, now); e.Duration != 6*time.Second || e.Cores != 6 {
		t.Errorf("one odd run changed the usual values: %+v", e)
	}
	if e := Expect(air, Record{}, runs(6, 6, 6), now); e.Duration != 0 || e.Cores != 6 {
		t.Errorf("a command that has never run has no usual time: %+v", e)
	}
	if e := Expect(air, Record{}, Record{}, now); e.Duration != 0 || e.Cores != 7.5 {
		t.Errorf("unknown command: %+v", e)
	}
}

func TestPeaksAreKeptThirtyDays(t *testing.T) {
	var daily Record
	for d := range 60 {
		// Every full build is a little smaller than the first one, and no-ops follow it.
		at := now.Add(time.Duration(d) * day)
		daily = daily.Add(clean(700*MiB-Bytes(min(d, 1))*MiB, time.Minute), air, at)
		for range 5 {
			daily = daily.Add(clean(8*MiB, time.Second), air, at)
		}
	}
	if got := daily.Highest(air, now.Add(60*day)); got != 700*MiB {
		t.Errorf("a full build yesterday is forgotten: %d MiB", got/MiB)
	}

	once := record(clean(700*MiB, 0), clean(8*MiB, 0), clean(8*MiB, 0), clean(8*MiB, 0), clean(8*MiB, 0), clean(8*MiB, 0))
	for _, c := range []struct {
		after time.Duration
		want  Bytes
	}{{30 * day, 700 * MiB}, {31 * day, 8 * MiB}} {
		if got := once.Highest(air, now.Add(c.after)); got != c.want {
			t.Errorf("after %v: %d MiB, want %d MiB", c.after, got/MiB, c.want/MiB)
		}
	}
	if got := record(failed(700*MiB, time.Hour)).Highest(air, now); got != 0 {
		t.Errorf("a command without a clean run counts as known: %d MiB", got/MiB)
	}
}

func TestAddLeavesTheOldRecordAlone(t *testing.T) {
	old := record(clean(1, 0), clean(2, 0), clean(3, 0), clean(4, 0), clean(5, 0))
	next := old.Add(clean(6, 0), air, now)
	old.Add(clean(7, 0), air, now)
	if len(next.Runs) != 5 || next.Runs[0].Peak != 2 || next.Runs[4].Peak != 6 || old.Runs[0].Peak != 1 {
		t.Errorf("old %v\nnext %v", old.Runs, next.Runs)
	}
}
