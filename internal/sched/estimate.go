package sched

import (
	"cmp"
	"slices"
	"time"
)

const (
	keptRuns      = 5
	peakMemory    = 30 * 24 * time.Hour
	familyRuns    = 3                // clean runs before a family speaks for a new command
	elsewhereRuns = 3                // an app the person opens once is gone from the smallest of these
	tellingRun    = 30 * time.Second // a failed run this long says something about an unknown command
)

// Expect predicts a command from its own record, then from its family's, then from the machine.
func Expect(m Machine, command, family Record, now time.Time) Estimate {
	command.Runs = command.Runs[max(0, len(command.Runs)-keptRuns):] // a file can hold more
	family.Runs = family.Runs[max(0, len(family.Runs)-keptRuns):]
	if len(command.Runs) > 0 {
		e := Estimate{
			Memory: command.withElsewhere(max(command.recent(), command.high(now)*3/4), m),
			Most:   command.Highest(m, now),
			Cores:  usual(command.Runs, func(r Run) float64 { return r.Cores }),
		}
		if !slices.ContainsFunc(command.Runs, func(r Run) bool { return r.Served }) {
			e.Duration = usual(command.Runs, func(r Run) time.Duration { return r.Duration })
			for i, r := range command.Runs {
				e.Times[i] = r.Duration
			}
		}
		return e
	}
	e := unknown(m)
	if len(family.Runs) >= familyRuns {
		recent := family.withElsewhere(family.recent(), m)
		e.Most = family.Highest(m, now)
		if leftBehind := e.Most > e.Memory && recent <= e.Memory; !leftBehind {
			e.Memory = max(recent, min(e.Most, e.Memory))
			e.Cores = usual(family.Runs, func(r Run) float64 { return r.Cores })
		}
	}
	e.Memory = max(e.Memory, command.high(now)) // left by failed runs, which only raise
	e.Most = max(e.Most, e.Memory)
	return e
}

// Add returns the record with one more finished run in it.
func (r Record) Add(run Run, m Machine, now time.Time) Record {
	if run.Served {
		run.Elsewhere = 0
	}
	if run.Clean || run.Served {
		if run.Peak == 0 {
			run.Peak = m.RAM / 64 // it ended before any sample
		}
		r.Runs = append(slices.Clone(r.Runs[max(0, len(r.Runs)-keptRuns+1):]), run)
	}
	if len(r.Runs) == 0 && run.Duration < tellingRun {
		return r
	}
	// A peak close to an older one renews it. Otherwise a full build every day would be
	// forgotten on day 31, because the one on day 1 was slightly larger.
	peak := Peak{run.Peak, now}
	r.Peaks = slices.DeleteFunc(slices.Clone(r.Peaks), func(p Peak) bool {
		if p.expired(now) {
			return true
		}
		if run.Peak < p.Bytes*9/10 {
			return false
		}
		peak.Bytes = max(peak.Bytes, p.Bytes)
		return true
	})
	r.Peaks = append(r.Peaks, peak)
	return r
}

func (r Record) Raised(other Record, now time.Time) Record {
	if other.high(now) > r.high(now) {
		r.Peaks = other.Peaks
	}
	return r
}

// Highest is the 30-day peak with the work done elsewhere.
// It is the value for Job.High.
func (r Record) Highest(m Machine, now time.Time) Bytes {
	if len(r.Runs) == 0 {
		return 0
	}
	return r.withElsewhere(max(r.recent(), r.high(now)), m)
}

func (r Record) high(now time.Time) Bytes {
	for _, p := range r.Peaks {
		if !p.expired(now) {
			return p.Bytes
		}
	}
	return 0
}

func (p Peak) expired(now time.Time) bool { return now.Sub(p.At) > peakMemory }

func (r Record) recent() (highest Bytes) {
	for _, run := range r.Runs {
		highest = max(highest, run.Peak)
	}
	return highest
}

// withElsewhere adds the work that the command hands to a process himem did not start.
func (r Record) withElsewhere(peak Bytes, m Machine) Bytes {
	last := r.Runs[max(0, len(r.Runs)-elsewhereRuns):]
	rest := slices.MinFunc(last, func(a, b Run) int { return cmp.Compare(a.Elsewhere, b.Elsewhere) }).Elsewhere
	return max(peak, min(peak+rest, unknown(m).Memory))
}

func unknown(m Machine) Estimate {
	return Estimate{Memory: min(4*GiB, m.RAM*3/16), Cores: float64(m.CPUs) * 3 / 4}
}

// longest is zero for a command without a clean run.
func (e Estimate) longest() time.Duration { return slices.Max(e.Times[:]) }

func (e Estimate) runs() (n int) {
	for _, t := range e.Times {
		if t > 0 {
			n++
		}
	}
	return n
}

// timeLeft predicts how much longer a job of this age runs: the mean of the past run times that
// are longer, less its age. It is zero when the job has outlived them all.
func (e Estimate) timeLeft(age time.Duration) time.Duration {
	age = max(0, age) // the clock may have been set back
	var sum, n time.Duration
	for _, t := range e.Times {
		if t > age {
			sum += t - age
			n++
		}
	}
	return sum / max(1, n)
}

// usual is the median, so one odd run does not change what is expected. Of two, it is the larger.
func usual[T cmp.Ordered](runs []Run, value func(Run) T) T {
	values := make([]T, len(runs))
	for i, r := range runs {
		values[i] = value(r)
	}
	slices.Sort(values)
	return values[len(values)/2]
}
