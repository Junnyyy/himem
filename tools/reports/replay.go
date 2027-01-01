package main

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
)

const (
	often       = 2 * time.Second
	swapIsShort = 256 * sched.MiB
	longest     = 24 * time.Hour
)

type policy func(sched.Snapshot) []sched.Decision

func noLimit(s sched.Snapshot) []sched.Decision { return startUpTo(math.MaxInt, s) }

func oneAtATime(s sched.Snapshot) []sched.Decision { return startUpTo(1, s) }

func startUpTo(limit int, s sched.Snapshot) (plan []sched.Decision) {
	running := 0
	for _, j := range s.Jobs {
		if !j.Waiting() {
			running++
		}
	}
	for _, j := range s.Jobs {
		if j.Waiting() {
			plan = append(plan, sched.Decision{PID: j.PID, Start: running < limit})
			running++
		}
	}
	return plan
}

type outcome struct {
	waits                 []time.Duration
	over, overlapped      excess
	startsOver, estimates int
	finished              int
	last                  time.Time
	unused                float64 // GB-seconds
}

type excess struct {
	time      time.Duration
	gbSeconds float64
}

func (e *excess) add(b sched.Bytes, d time.Duration) {
	if b > 0 {
		e.time += d
		e.gbSeconds += float64(b) / float64(sched.GiB) * d.Seconds()
	}
}

type running struct {
	sched.Job
	task  *task
	grown sched.Bytes
}

type world struct {
	workload
	outcome
	supply supply
	shape  shape
	policy policy
	noise  *rand.Rand
	now    time.Time
	due    []time.Time
	next   map[int][]int
	jobs   []*running
	known  sched.History
	turns  sched.Turns
	free   sched.Bytes
	beside sched.Bytes
	spare  sched.Bytes
}

// replay runs the commands again in simulated time. Without a policy they start when the log says.
func (w workload) replay(s supply, sh shape, p policy, seed uint64) outcome {
	known := sched.History{Records: maps.Clone(w.before.Records), Seen: map[string]time.Time{}}
	r := &world{workload: w, supply: s, shape: sh, policy: p, known: known, next: map[int][]int{}, now: w.tasks[0].Submitted, free: w.edge}
	if seed > 0 {
		r.noise = rand.New(rand.NewPCG(seed, 0))
	}
	r.waits, r.due = make([]time.Duration, len(w.tasks)), make([]time.Time, len(w.tasks))
	end := w.tasks[0].Submitted
	for i, t := range w.tasks {
		if t.after < 0 {
			r.due[i] = t.Submitted
		} else {
			r.next[t.after] = append(r.next[t.after], i)
		}
		if t.ended().After(end) {
			end = t.ended()
		}
	}
	for r.finished < len(w.tasks) && r.now.Before(end.Add(longest)) && r.advance() {
		r.finish()
		r.arrive()
		r.measure()
		r.start()
		r.spare = r.claimedInVain()
	}
	for _, j := range r.jobs {
		if j.Waiting() {
			r.waits[j.PID-1] = r.now.Sub(j.Submitted)
		}
	}
	return r.outcome
}

func (w *world) advance() bool {
	var next time.Time
	sooner := func(t time.Time) {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	for _, t := range w.due {
		sooner(t)
	}
	for _, j := range w.jobs {
		sooner(w.now.Add(often))
		sooner(j.leaves())
		if w.policy == nil && j.Waiting() {
			sooner(j.task.started())
		}
	}
	if next.IsZero() {
		return false
	}
	passed := next.Sub(w.now)
	w.over.add(w.edge-w.free, passed)
	w.overlapped.add(min(w.edge-w.free, w.beside), passed)
	w.unused += float64(w.spare) / float64(sched.GiB) * passed.Seconds()
	w.now = next
	return true
}

// leaves is when a command ends. A cancelled one waits as long as it did in the log. If it starts
// sooner, it leaves at once, because nothing tells what it would have used.
func (j *running) leaves() time.Time {
	switch {
	case j.task.Stopped && !j.Waiting():
		return j.Started
	case j.task.Stopped:
		return j.Submitted.Add(j.task.Wait)
	case j.Waiting():
		return time.Time{}
	}
	return j.Started.Add(j.task.Duration)
}

func (w *world) finish() {
	w.jobs = slices.DeleteFunc(w.jobs, func(j *running) bool {
		if end := j.leaves(); end.IsZero() || end.After(w.now) {
			return false
		}
		if t := j.task; !t.Stopped && !t.unfinished {
			run := t.Run.Run
			run.Clean = run.Clean && !t.Incomplete
			w.known.Learn(t.keys, run, w.machine, w.now)
		}
		for _, i := range w.next[j.PID-1] {
			w.due[i] = w.following(w.tasks[i])
		}
		w.finished++
		w.last = w.now
		return true
	})
	for _, j := range w.jobs {
		if j.Waiting() {
			w.expect(j)
		}
	}
}

func (w *world) following(t task) time.Time {
	gap := t.gap
	if gap > longestThought {
		if t.Submitted.After(w.now) {
			return t.Submitted
		}
		gap = 0
	}
	if w.noise != nil {
		gap = time.Duration(float64(gap)*math.Exp(0.2*w.noise.NormFloat64())) + time.Duration(w.noise.Int64N(int64(time.Second)))
	}
	return w.now.Add(gap)
}

func (w *world) expect(j *running) {
	j.Estimate = w.known.Estimate(j.task.keys, w.machine, w.now)
}

func (w *world) arrive() {
	for i, at := range w.due {
		if at.IsZero() || at.After(w.now) {
			continue
		}
		w.due[i] = time.Time{}
		t := &w.tasks[i]
		j := &running{task: t, Job: sched.Job{PID: i + 1, Session: t.session(), Submitted: w.now, Delegates: t.delegates}}
		if t.Unscheduled {
			w.run(j)
		} else {
			w.expect(j)
		}
		w.jobs = append(w.jobs, j)
	}
}

func (w *world) run(j *running) {
	j.Started, j.GrewAt, j.ProgressAt = w.now, w.now, w.now
	w.waits[j.PID-1] = w.now.Sub(j.Submitted)
	if w.free < w.edge {
		w.startsOver++
	}
	if j.Estimate.Memory == j.task.Estimate.Memory && !j.task.Stopped {
		w.estimates++
	}
}

func (w *world) measure() {
	var held, largest sched.Bytes
	for _, j := range w.jobs {
		if j.Waiting() {
			continue
		}
		j.Footprint = j.task.footprint(w.shape, w.now.Sub(j.Started))
		j.Highest = max(j.Highest, j.Footprint)
		if j.Highest > j.grown && j.Highest-j.grown >= j.grown/20 {
			j.grown, j.GrewAt = j.Highest, w.now
		}
		if j.Demand = j.task.Cores; j.Demand >= 0.1 {
			j.ProgressAt = w.now
		}
		held += j.Footprint
		largest = max(largest, j.Footprint)
	}
	w.free, w.beside = w.supply.at(w.now)-held, held-largest
}

func (w *world) start() {
	s := sched.Snapshot{Now: w.now, Machine: w.machine}
	s.Machine.Free, s.Machine.MemoryShort = max(0, w.free), w.edge-w.free >= swapIsShort
	byPID := map[int]*running{}
	for _, j := range w.jobs {
		s.Jobs = append(s.Jobs, j.Job)
		byPID[j.PID] = j
	}
	w.turns.Observe(s)
	s.Turns = w.turns
	plan := w.policy
	if plan == nil {
		plan = w.asLogged
	}
	for _, d := range plan(s) {
		if j := byPID[d.PID]; d.Start {
			w.turns.Start(s.Machine, j.Job, d)
			w.run(j)
		}
	}
}

// claimedInVain is what himem holds back for growth that will not come while another command waits.
func (w *world) claimedInVain() (sum sched.Bytes) {
	if !slices.ContainsFunc(w.jobs, func(j *running) bool { return j.Waiting() && !j.task.Stopped }) {
		return 0
	}
	s := sched.Snapshot{Now: w.now, Machine: w.machine}
	empty := sched.Room(s)
	for _, j := range w.jobs {
		if !j.Waiting() {
			s.Jobs = []sched.Job{j.Job}
			claim, growth := empty-sched.Room(s), max(0, j.task.Peak-j.Footprint)
			sum += max(0, claim-growth)
		}
	}
	return sum
}

func (w *world) asLogged(s sched.Snapshot) (plan []sched.Decision) {
	for _, j := range s.Jobs {
		if j.Waiting() {
			plan = append(plan, sched.Decision{PID: j.PID, Start: !w.tasks[j.PID-1].started().After(s.Now)})
		}
	}
	return plan
}
