package sched

import (
	"cmp"
	"slices"
	"time"
)

const (
	keptRuns      = 5
	peakMemory    = 30 * 24 * time.Hour
	provenRuns    = 3
	elsewhereRuns = 3
	tellingRun    = 30 * time.Second
	watchedRun    = 2 * time.Second
)

func Expect(m Machine, command, family Record, now time.Time) Estimate {
	command.Runs = command.Runs[max(0, len(command.Runs)-keptRuns):]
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
	if family.describesOthers() {
		recent := family.withElsewhere(family.recent(), m)
		e.Most = family.Highest(m, now)
		if leftBehind := e.Most > e.Memory && recent <= e.Memory; !leftBehind {
			e.Memory = max(recent, min(e.Most, e.Memory))
			e.Cores = usual(family.Runs, func(r Run) float64 { return r.Cores })
		}
		if len(family.Runs) < provenRuns {
			e.Most = max(e.Most, unknown(m).Memory)
		}
	}
	e.Memory = max(e.Memory, command.high(now))
	e.Most = max(e.Most, e.Memory)
	return e
}

func (r Record) describesOthers() bool {
	return len(r.Runs) >= provenRuns || slices.ContainsFunc(r.Runs, func(run Run) bool { return run.Duration >= watchedRun })
}

func (r Record) Add(run Run, m Machine, now time.Time) Record {
	if run.Served {
		run.Elsewhere = 0
	}
	if run.Clean || run.Served {
		if run.Peak == 0 {
			run.Peak = m.RAM / 64
		}
		r.Runs = append(slices.Clone(r.Runs[max(0, len(r.Runs)-keptRuns+1):]), run)
	}
	if len(r.Runs) == 0 && run.Duration < tellingRun {
		return r
	}
	renewedPeak := Peak{run.Peak, now}
	r.Peaks = slices.DeleteFunc(slices.Clone(r.Peaks), func(p Peak) bool {
		if p.expired(now) {
			return true
		}
		if run.Peak < p.Bytes*9/10 {
			return false
		}
		renewedPeak.Bytes = max(renewedPeak.Bytes, p.Bytes)
		return true
	})
	r.Peaks = append(r.Peaks, renewedPeak)
	return r
}

func (r Record) Raised(other Record, now time.Time) Record {
	if other.high(now) > r.high(now) {
		r.Peaks = other.Peaks
	}
	return r
}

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

func (r Record) withElsewhere(peak Bytes, m Machine) Bytes {
	last := r.Runs[max(0, len(r.Runs)-elsewhereRuns):]
	rest := slices.MinFunc(last, func(a, b Run) int { return cmp.Compare(a.Elsewhere, b.Elsewhere) }).Elsewhere
	return max(peak, min(peak+rest, unknown(m).Memory))
}

func unknown(m Machine) Estimate {
	return Estimate{Memory: min(4*GiB, m.RAM*3/16), Cores: float64(m.CPUs) * 3 / 4}
}

func (e Estimate) longest() time.Duration { return slices.Max(e.Times[:]) }

func (e Estimate) runs() (n int) {
	for _, t := range e.Times {
		if t > 0 {
			n++
		}
	}
	return n
}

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

func usual[T cmp.Ordered](runs []Run, value func(Run) T) T {
	values := make([]T, len(runs))
	for i, r := range runs {
		values[i] = value(r)
	}
	slices.Sort(values)
	return values[len(values)/2]
}
