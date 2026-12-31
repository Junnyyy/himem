package sched

import (
	"slices"
	"time"
)

const (
	recently  = 15 * time.Second // demand and progress are judged over this time
	quiet     = time.Minute      // the peak of a light job is behind it when it has not grown for this long
	quietBusy = 5 * time.Minute  // the same for a busy job, which may have a link step ahead
	fade      = time.Minute      // the claim of a settled job falls to zero over this time
	laneCores = 2
)

// load is what the running jobs hold of the machine and what they leave.
type load struct {
	now     time.Time
	machine Machine
	room    Bytes   // after the floor and every claim
	cores   float64 // under the core limit
	held    Bytes   // footprints and claims of all running jobs
	lane    lane    // the part of the above that small jobs take
	running [busy + 1]int
	ends    []end // soonest first
}

// lane is what small jobs hold. They start at once while it has space.
type lane struct {
	peak  Bytes
	held  Bytes
	cores float64
}

// standing says whether the head should wait for a running job.
type standing int

const (
	idle    standing = iota // makes no progress
	light                   // makes progress, but its end would free next to nothing
	settled                 // may never end, so a head waits for it only so long
	busy
)

// share is what one running job adds to the load.
type share struct {
	held     Bytes
	cores    float64
	lane     lane
	standing standing
}

// end is the predicted end of a job.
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
	claim, cores := j.claim(l.now), j.demand(l.now)
	s := share{held: j.Footprint + claim, cores: cores}
	if l.laneTakes(j) {
		s.lane = lane{peak: j.peak(), held: s.held, cores: cores}
	}
	switch {
	case !j.progressing(l.now):
		s.standing = idle
	case s.lane.peak > 0:
		s.standing = light
	case j.settledFor(l.now) < 0:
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
	l.running[s.standing]++

	if left := j.Estimate.timeLeft(l.now.Sub(j.Started)); s.standing != idle && left > 0 {
		at := l.now.Add(left)
		i, _ := slices.BinarySearchFunc(l.ends, at, func(e end, at time.Time) int { return e.at.Compare(at) })
		l.ends = slices.Insert(l.ends, i, end{at, s})
	}
}

// finishNext moves the clock to the next predicted end.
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
	l.running[s.standing]--
}

// lack names what keeps j from fitting, and is empty when it fits. Spare is
// what j may use although small jobs hold it.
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
	size, cores := l.machine.RAM/64, j.demand(l.now)
	return j.High > 0 && cores <= 1 &&
		l.lane.peak+j.peak() <= size && l.lane.cores+cores <= laneCores
}

// worthWaiting reports whether a head that has waited this long gains from the end of a running job.
func (l *load) worthWaiting(waited time.Duration) bool {
	return l.running[busy] > 0 || l.running[settled] > 0 && waited < patience
}

func (l *load) progressing() int {
	return l.running[light] + l.running[settled] + l.running[busy]
}

func (j Job) peak() Bytes { return max(j.High, j.Footprint, j.Expected()) }

// demand is the estimate until the job has run long enough to be measured. A job that himem
// did not admit has no estimate.
func (j Job) demand(now time.Time) float64 {
	if j.Waiting() || j.Estimate.Cores > 0 && (j.Delegates || now.Sub(j.Started) < recently) {
		return j.Estimate.Cores
	}
	return j.Demand
}

func (j Job) progressing(now time.Time) bool {
	return j.Delegates || now.Sub(later(j.Started, j.ProgressAt)) < recently
}

// settledFor is negative until the peak of the job seems to be behind it: it is quiet, and
// the job has run for twice its usual time.
func (j Job) settledFor(now time.Time) time.Duration {
	flat := quiet
	if j.demand(now) >= 1 {
		flat = quietBusy
	}
	return min(now.Sub(j.Started)-2*j.Estimate.Duration, now.Sub(later(j.Started, j.GrewAt))-flat)
}

func (j Job) Settled(now time.Time) bool { return j.settledFor(now) >= 0 }

// Expected is the estimate, or a higher one once the job has proved it too low. A job that
// himem did not admit has none.
func (j Job) Expected() Bytes {
	if highest := max(j.Highest, j.Footprint); j.Estimate.Memory > 0 && highest > j.Estimate.Memory {
		return max(j.Estimate.Most, highest*6/5)
	}
	return j.Estimate.Memory
}

// claim is the memory that the job has yet to use.
func (j Job) claim(now time.Time) Bytes {
	rest := max(0, j.Expected()-j.Footprint)
	since := j.settledFor(now)
	switch {
	case !j.progressing(now) || since >= fade:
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
