package sched

import (
	"slices"
	"time"
)

const (
	recently  = 15 * time.Second
	quiet     = time.Minute
	quietBusy = 5 * time.Minute
	fade      = time.Minute
	unproven  = 5 * time.Minute
	laneCores = 2
)

type load struct {
	now     time.Time
	machine Machine
	room    Bytes
	cores   float64
	held    Bytes
	lane    lane
	running [busy + 1]int
	ends    []end
}

type lane struct {
	peak     Bytes
	held     Bytes
	cores    float64
	outgrown int
}

type standing int

const (
	idle standing = iota
	light
	settled
	busy
)

type share struct {
	held     Bytes
	cores    float64
	lane     lane
	standing standing
}

type end struct {
	at    time.Time
	share share
}

func measure(s Snapshot) load {
	l := load{
		now:     s.Now,
		machine: s.Machine,
		room:    s.Machine.Free - s.Machine.floor(),
		cores:   s.Machine.coreLimit(),
	}
	for _, j := range s.Jobs {
		if !j.Waiting() {
			l.add(j)
		}
	}
	return l
}

func (l *load) start(j Job) {
	j.Started = l.now
	l.add(j)
}

func (l *load) add(j Job) {
	claim, cores := j.claim(l.machine, l.now), j.demand(l.now)
	s := share{held: j.Footprint + claim, cores: cores}
	small := l.laneTakes(j)
	switch {
	case small:
		s.lane = lane{peak: j.peak(), held: s.held, cores: cores}
	case j.outgrew(l.machine) && j.settledFor(l.machine, l.now) < 0:
		s.lane.outgrown = 1
	}
	switch {
	case !j.progressing(l.machine, l.now):
		s.standing = idle
	case small:
		s.standing = light
	case j.settledFor(l.machine, l.now) < 0:
		s.standing = busy
	case claim == 0 && cores < 1:
		s.standing = light
	default:
		s.standing = settled
	}

	l.room -= claim
	l.cores -= cores
	l.held += s.held
	l.lane.peak += s.lane.peak
	l.lane.held += s.lane.held
	l.lane.cores += s.lane.cores
	l.lane.outgrown += s.lane.outgrown
	l.running[s.standing]++

	if left := j.Estimate.timeLeft(l.now.Sub(j.Started)); s.standing != idle && left > 0 {
		at := l.now.Add(left)
		i, _ := slices.BinarySearchFunc(l.ends, at, func(e end, at time.Time) int { return e.at.Compare(at) })
		l.ends = slices.Insert(l.ends, i, end{at, s})
	}
}

func (l *load) finishNext() {
	next := l.ends[0]
	l.ends = l.ends[1:]
	l.now = next.at
	s := next.share
	l.room += s.held
	l.cores += s.cores
	l.held -= s.held
	l.lane.peak -= s.lane.peak
	l.lane.held -= s.lane.held
	l.lane.cores -= s.lane.cores
	l.lane.outgrown -= s.lane.outgrown
	l.running[s.standing]--
}

func (l *load) lack(j Job, spare lane) Reason {
	memory, cores := j.Estimate.Memory-spare.held, j.Estimate.Cores-spare.cores
	switch {
	case l.machine.MemoryShort:
		return MemoryShort
	case l.machine.Hot:
		return TooHot
	case memory > l.room && j.Estimate.Memory > l.machine.RAM-l.machine.floor():
		return NeedsMac
	case memory > l.room && j.Estimate.Memory > l.room+l.held:
		return NeedsApps
	case memory > l.room:
		return NeedsMemory
	case cores > l.cores:
		return NeedsCores
	}
	return ""
}

func (l *load) laneTakes(j Job) bool {
	cores := j.demand(l.now)
	closed := j.Waiting() && l.lane.outgrown > 0
	return !closed && j.expectedSmall(l.machine) && cores <= 1 &&
		l.lane.peak+j.peak() <= l.machine.laneSize() && l.lane.cores+cores <= laneCores
}

func (m Machine) laneSize() Bytes { return m.RAM / 64 }

func (j Job) expectedSmall(m Machine) bool {
	return j.Estimate.Most > 0 && j.Estimate.Most <= m.laneSize()
}

func (j Job) outgrew(m Machine) bool {
	if guessed := j.Estimate.runs() == 0; guessed {
		return j.expectedSmall(m) && j.peak() > m.laneSize()
	}
	return j.expectedSmall(m) && max(j.Highest, j.Footprint) > m.laneSize()
}

func (l *load) worthWaiting(waited time.Duration) bool {
	return l.running[busy] > 0 || l.running[settled] > 0 && waited < patience
}

func (l *load) progressing() int {
	return l.running[light] + l.running[settled] + l.running[busy]
}

func (j Job) peak() Bytes { return max(j.Estimate.Most, j.Footprint, j.Expected()) }

func (j Job) demand(now time.Time) float64 {
	if j.Waiting() || j.Estimate.Cores > 0 && (j.Delegates || now.Sub(j.Started) < recently) {
		return j.Estimate.Cores
	}
	return j.Demand
}

func (j Job) progressing(m Machine, now time.Time) bool {
	return j.Delegates || now.Sub(later(j.Started, j.ProgressAt)) < recently || j.MayStall(m, now)
}

// A job that waits for swapped pages can use as little CPU as an idle one.
func (j Job) MayStall(m Machine, now time.Time) bool {
	return m.tight() && now.Sub(j.Started) < unproven && max(j.Highest, j.Footprint) > m.laneSize()
}

func (j Job) settledFor(m Machine, now time.Time) time.Duration {
	if j.MayStall(m, now) {
		return -1
	}
	return j.flatFor(now)
}

func (j Job) flatFor(now time.Time) time.Duration {
	flat := quiet
	if j.demand(now) >= 1 {
		flat = quietBusy
	}
	return min(now.Sub(j.Started)-2*j.Estimate.Duration, now.Sub(later(j.Started, j.GrewAt))-flat)
}

func (j Job) Settled(now time.Time) bool { return j.flatFor(now) >= 0 }

func (j Job) Expected() Bytes {
	if highest := max(j.Highest, j.Footprint); j.Estimate.Memory > 0 && highest > j.Estimate.Memory {
		return max(j.Estimate.Most, highest*6/5)
	}
	return j.Estimate.Memory
}

func (j Job) claim(m Machine, now time.Time) Bytes {
	rest := max(0, j.Expected()-j.Footprint)
	since := j.settledFor(m, now)
	switch {
	case !j.progressing(m, now) || since >= fade:
		return 0
	case since > 0:
		return rest - Bytes(float64(rest)*since.Seconds()/fade.Seconds())
	}
	return rest
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
