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
	if len(command.Runs) > 0 {
		peak := max(command.recent(), command.high(now)/2)
		return Estimate{
			Memory:   withMargin(command.withElsewhere(peak, m)),
			Cores:    usual(command.Runs, func(r Run) float64 { return r.Cores }),
			Duration: usual(command.Runs, func(r Run) time.Duration { return r.Duration }),
		}
	}
	e := unknown(m)
	if len(family.Runs) >= familyRuns {
		e.Memory = withMargin(family.Highest(m, now))
		e.Cores = usual(family.Runs, func(r Run) float64 { return r.Cores })
	}
	e.Memory = max(e.Memory, withMargin(command.high(now))) // left by failed runs, which only raise
	return e
}

// Add returns the record with one more finished run in it.
func (r Record) Add(run Run, m Machine, now time.Time) Record {
	if run.Clean {
		if run.Peak == 0 {
			run.Peak = m.RAM / 64 // it ended before any sample
		}
		r.Runs = append(slices.Clone(r.Runs[max(0, len(r.Runs)-keptRuns+1):]), run)
	}
	if len(r.Runs) == 0 && run.Duration < tellingRun {
		return r
	}
	// A peak close to the highest renews it. Otherwise a full build every day would be
	// forgotten on day 31, because the one on day 1 was slightly larger.
	if high := r.high(now); run.Peak >= high*9/10 {
		r.High, r.HighAt = max(high, run.Peak), now
	}
	return r
}

// Highest is the 30-day peak with the work done elsewhere, or zero without a clean run.
// It is the value for Job.High.
func (r Record) Highest(m Machine, now time.Time) Bytes {
	if len(r.Runs) == 0 {
		return 0
	}
	return r.withElsewhere(max(r.recent(), r.high(now)), m)
}

func (r Record) high(now time.Time) Bytes {
	if now.Sub(r.HighAt) > peakMemory {
		return 0
	}
	return r.High
}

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

func withMargin(peak Bytes) Bytes { return peak * 11 / 10 }

// usual is the median, so one odd run does not change what is expected. Of two, it is the larger.
func usual[T cmp.Ordered](runs []Run, value func(Run) T) T {
	values := make([]T, len(runs))
	for i, r := range runs {
		values[i] = value(r)
	}
	slices.Sort(values)
	return values[len(values)/2]
}
