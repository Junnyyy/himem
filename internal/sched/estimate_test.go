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

func TestExpectedMemory(t *testing.T) {
	full, noop := clean(700*MiB, time.Minute), clean(8*MiB, time.Second)
	thin := Run{Peak: 20 * MiB, Elsewhere: 2 * GiB, Duration: time.Minute, Clean: true}
	thinNoApp := thin
	thinNoApp.Elsewhere = 0
	huge := clean(12*GiB, 7*time.Minute)

	for _, c := range []struct {
		name            string
		command, family Record
		want            Bytes
	}{
		{"unknown command", Record{}, Record{}, 3 * GiB},
		{"highest of the last five runs", record(clean(2*GiB, 0), clean(GiB, 0)), Record{}, 2 * GiB},
		{"no-op builds leave three quarters of what a full build costs", record(full, noop, noop, noop, noop, noop), Record{}, 525 * MiB},
		{"a run that ended before any sample", record(clean(0, 0)), Record{}, 256 * MiB},
		{"a failed run raises", record(clean(GiB, 0), failed(4*GiB, time.Second)), Record{}, 3 * GiB},
		{"a failed run does not lower", record(clean(GiB, 0), failed(MiB, time.Hour)), Record{}, GiB},
		{"a long failed run raises an unknown command", record(failed(4*GiB, time.Minute)), Record{}, 4 * GiB},
		{"a long failed run does not lower an unknown command", record(failed(MiB, time.Minute)), Record{}, 3 * GiB},
		{"a short failed run says nothing about an unknown command", record(failed(4*GiB, 29*time.Second)), Record{}, 3 * GiB},
		{"new arguments take the family's highest peak", Record{}, record(full, noop, noop), 700 * MiB},
		{"new arguments after a large run of the family", Record{}, record(noop, noop, huge), 12 * GiB},
		{"a large run that the family has left behind", Record{}, record(huge, noop, noop, noop, noop, noop), 3 * GiB},
		{"a large run of the family that someone stopped", Record{}, record(noop, noop, noop, failed(12*GiB, 7*time.Minute)), 3 * GiB},
		{"one clean run of the family", Record{}, record(clean(GiB, time.Minute)), GiB},
		{"one clean run of the family too quick to watch", Record{}, record(noop), 3 * GiB},
		{"three of them", Record{}, record(noop, noop, noop), 8 * MiB},
		{"one large clean run of the family", Record{}, record(huge), 12 * GiB},
		{"failed runs of the family", Record{}, record(failed(MiB, time.Hour), failed(MiB, time.Hour), failed(MiB, time.Hour)), 3 * GiB},
		{"a command's own record goes before the family's", record(noop), record(full, full, full), 8 * MiB},
		{"work done elsewhere counts", record(thin, thin, thin), Record{}, 2*GiB + 20*MiB},
		{"an app that opened during one run does not", record(thin, thinNoApp), Record{}, 20 * MiB},
		{"nor does one that opened four runs ago", record(thinNoApp, thin, thin, thin), Record{}, 2*GiB + 20*MiB},
	} {
		if got := Expect(air, c.command, c.family, now).Memory; got != c.want {
			t.Errorf("%s: %d MiB, want %d MiB", c.name, got/MiB, c.want/MiB)
		}
	}
}

func TestWorkDoneElsewhereStopsAtTheUnknownEstimate(t *testing.T) {
	r := record(Run{Peak: GiB, Elsewhere: 9 * GiB, Clean: true})
	if got := Expect(air, r, Record{}, now).Memory; got != 3*GiB {
		t.Errorf("got %d MiB", got/MiB)
	}
	r = record(Run{Peak: 5 * GiB, Elsewhere: 9 * GiB, Clean: true})
	if got := Expect(air, r, Record{}, now).Memory; got != 5*GiB {
		t.Errorf("a command above it: got %d MiB", got/MiB)
	}
}

func TestMostRestsOnAllOfTheThirtyDayPeak(t *testing.T) {
	noop := clean(8*MiB, time.Second)
	e := Expect(air, record(clean(700*MiB, time.Minute), noop, noop, noop, noop, noop), Record{}, now)
	if e.Most != 700*MiB {
		t.Errorf("%d MiB", e.Most/MiB)
	}
	e = Expect(air, Record{}, record(clean(12*GiB, time.Minute), noop, noop, noop, noop, noop), now)
	if e.Most != 12*GiB {
		t.Errorf("new arguments: %d MiB", e.Most/MiB)
	}
}

func TestMostRestsOnAFamilyOnlyAfterThreeCleanRuns(t *testing.T) {
	var family Record
	for n, want := range []Bytes{3 * GiB, 3 * GiB, 3 * GiB, 64 * MiB} {
		if got := Expect(air, Record{}, family, now).Most; got != want {
			t.Errorf("%d runs: %d MiB, want %d MiB", n, got/MiB, want/MiB)
		}
		family = family.Add(clean(64*MiB, time.Second), air, now)
	}
}

func TestAFamilyThatLeftALargeRunBehindSaysNoMoreThanAnUnknownCommand(t *testing.T) {
	small := Run{Peak: 128 * MiB, Cores: 1, Duration: time.Second, Clean: true}
	family := record(clean(7*GiB, time.Minute), small, small, small, small, small)
	starts := func(family Record) (n int) {
		s := Snapshot{Now: now, Machine: Machine{CPUs: 10, RAM: 16 * GiB, Free: 13 * GiB}}
		for pid := range 4 {
			s.Jobs = append(s.Jobs, Job{PID: pid + 2, Submitted: now, Estimate: Expect(s.Machine, Record{}, family, now)})
		}
		for _, d := range Decide(s) {
			if d.Start {
				n++
			}
		}
		return n
	}
	if got, unknown := starts(family), starts(Record{}); got != unknown {
		t.Errorf("%d commands start together, and %d unknown ones", got, unknown)
	}
}

func TestAFileWithMoreRunsCountsTheLastFive(t *testing.T) {
	noop := clean(8*MiB, time.Second)
	r := record(clean(12*GiB, time.Minute), noop, noop, noop, noop, noop)
	r.Runs = append([]Run{clean(12*GiB, time.Minute)}, r.Runs...)
	if got := Expect(air, Record{}, r, now).Memory; got != 3*GiB {
		t.Errorf("%d MiB", got/MiB)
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

func TestAnExpiredPeakLeavesTheNextOne(t *testing.T) {
	r := Record{}.Add(clean(5*GiB, time.Minute), air, now.Add(-31*day))
	r = r.Add(clean(4*GiB, time.Minute), air, now.Add(-day))
	for range 5 {
		r = r.Add(clean(64*MiB, time.Second), air, now)
	}
	if got := r.Highest(air, now); got != 4*GiB {
		t.Errorf("%d MiB, want the 4 GiB of yesterday", got/MiB)
	}
}

func TestPeaksStayFew(t *testing.T) {
	var r Record
	for i := range 10_000 {
		r = r.Add(clean(40*GiB-Bytes(i)*4*MiB, time.Second), air, now.Add(time.Duration(i)*time.Minute))
	}
	if n := len(r.Peaks); n > 100 {
		t.Errorf("%d peaks", n)
	}
}

func TestAClockSetBackMakesNoHistory(t *testing.T) {
	if left := Expect(air, Record{}, Record{}, now).timeLeft(-time.Minute); left != 0 {
		t.Errorf("a command that has never run ends in %v", left)
	}
}
