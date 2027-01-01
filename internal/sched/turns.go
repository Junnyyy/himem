package sched

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"
)

const (
	guess   = 20 * time.Second
	absent  = 10 * time.Minute
	overdue = time.Hour
)

type Turns struct {
	Clock    float64
	Finish   map[string]float64
	Active   map[string]time.Time
	Jobs     map[int]Turn
	Observed time.Time
}

type Turn struct {
	Session   string
	Submitted time.Time
	Arrived   float64
	Tagged    bool
	Tag       float64
	Started   bool
	Rate      float64
	Reserve   float64
	Delayed   time.Duration
	Seen      time.Time
}

func (t *Turns) Observe(s Snapshot) {
	if !slices.ContainsFunc(s.Jobs, func(j Job) bool { return j.Waiting() || j.progressing(s.Machine, s.Now) }) {
		*t = Turns{}
		return
	}
	if t.Finish == nil {
		t.Finish, t.Jobs = map[string]float64{}, map[int]Turn{}
	}
	if t.Active == nil {
		t.Active = map[string]time.Time{}
	}
	// The Mac may have slept, and its clock may have been set back.
	elapsed := max(0, min(s.Now.Sub(t.Observed), recently)).Seconds()
	t.Observed = s.Now

	for pid, turn := range t.Jobs {
		t.use(&turn, turn.Rate*elapsed)
		t.Jobs[pid] = turn
	}
	first := map[string]bool{}
	for _, j := range s.Jobs {
		if old := t.Jobs[j.PID]; !old.is(j) {
			t.release(&old)
		}
		turn := t.of(j)
		turn.Seen, turn.Rate = s.Now, 0
		switch {
		case j.Waiting():
			if !first[j.Session] {
				t.tag(&turn)
			}
			first[j.Session] = true
		case j.progressing(s.Machine, s.Now):
			turn.Started, turn.Rate = true, s.Machine.share(j.Footprint+j.claim(s.Machine, s.Now), j.demand(s.Now))
		default:
			turn.Started = true
			t.release(&turn)
		}
		t.Jobs[j.PID] = turn
	}
	t.forget(s)
}

func (t *Turns) forget(s Snapshot) {
	for pid, turn := range t.Jobs {
		if gone := s.Now.Sub(turn.Seen); gone != 0 && (turn.Started || gone > absent) {
			t.release(&turn)
			delete(t.Jobs, pid)
		} else if gone == 0 {
			t.Active[turn.Session] = s.Now
		}
	}
	for session, seen := range t.Active {
		if s.Now.Sub(seen) > absent {
			delete(t.Active, session)
			delete(t.Finish, session)
		}
	}
}

func (t *Turns) Start(m Machine, j Job, d Decision) {
	turn := t.of(j)
	t.tag(&turn)
	if d.Head {
		t.Clock = max(t.Clock, turn.Tag)
	}
	t.reserve(&turn, m.cost(j.Estimate))
	turn.Started, turn.Rate = true, m.share(j.Estimate.Memory, j.Estimate.Cores)
	t.Jobs[j.PID] = turn
	t.tagNext(j.Session)
	if head, ok := t.Jobs[d.Delays]; ok {
		head.Delayed += j.Estimate.longest()
		t.Jobs[d.Delays] = head
	}
}

func (t *Turns) tagNext(session string) {
	next := 0
	for pid, turn := range t.Jobs {
		if turn.Session != session || turn.Started || !turn.Seen.Equal(t.Observed) {
			continue
		}
		if best := t.Jobs[next]; next == 0 || cmp.Or(turn.Submitted.Compare(best.Submitted), cmp.Compare(pid, next)) < 0 {
			next = pid
		}
	}
	if turn, ok := t.Jobs[next]; ok {
		t.tag(&turn)
		t.Jobs[next] = turn
	}
}

func (t *Turns) of(j Job) Turn {
	if turn, ok := t.Jobs[j.PID]; ok && turn.is(j) {
		return turn
	}
	return Turn{Session: j.Session, Submitted: j.Submitted, Arrived: t.Clock}
}

func (t *Turns) tag(turn *Turn) {
	if !turn.Tagged {
		turn.Tagged, turn.Tag = true, max(turn.Arrived, t.Finish[turn.Session])
	}
}

func (t *Turns) reserve(turn *Turn, cost float64) {
	reserveBeforeArrival := turn.Arrived - t.Finish[turn.Session]
	for _, other := range t.Jobs {
		if other.Session == turn.Session {
			reserveBeforeArrival += other.Reserve
		}
	}
	for _, pid := range slices.Sorted(maps.Keys(t.Jobs)) {
		if other := t.Jobs[pid]; other.Session == turn.Session && other.Reserve > 0 && reserveBeforeArrival > 0 {
			lost := min(reserveBeforeArrival, other.Reserve)
			other.Reserve -= lost
			reserveBeforeArrival -= lost
			t.Jobs[pid] = other
		}
	}
	turn.Reserve = cost
	t.Finish[turn.Session] = max(t.Finish[turn.Session], turn.Arrived) + cost
}

func (t *Turns) use(turn *Turn, cost float64) {
	reserved := min(cost, turn.Reserve)
	turn.Reserve -= reserved
	if cost > reserved {
		t.Finish[turn.Session] += cost - reserved
	}
}

func (t *Turns) release(turn *Turn) {
	if turn.Reserve > 0 {
		t.Finish[turn.Session] -= turn.Reserve
		turn.Reserve = 0
	}
}

func (t Turn) is(j Job) bool { return t.Submitted.Equal(j.Submitted) }

func (t *Turns) queue(now time.Time, m Machine, jobs []Job) []Job {
	var waiting []Job
	for _, j := range jobs {
		if j.Waiting() {
			waiting = append(waiting, j)
		}
	}
	if len(waiting) < 2 {
		return waiting
	}
	tags := map[int]float64{}
	finish, last := maps.Clone(t.Finish), map[string]float64{}
	if finish == nil {
		finish = map[string]float64{}
	}
	for _, j := range waiting {
		turn := t.of(j)
		if !turn.Tagged {
			turn.Tag = max(turn.Arrived, finish[j.Session], last[j.Session])
		}
		tags[j.PID], last[j.Session] = turn.Tag, turn.Tag
		finish[j.Session] = max(turn.Arrived, finish[j.Session]) + m.cost(j.Estimate)
		if now.Sub(j.Submitted) >= overdue {
			tags[j.PID] = math.Inf(-1)
		}
	}
	slices.SortStableFunc(waiting, func(a, b Job) int { return cmp.Compare(tags[a.PID], tags[b.PID]) })
	return waiting
}

func (m Machine) share(memory Bytes, cores float64) float64 {
	return max(float64(memory)/float64(m.RAM-m.floor()), cores/m.coreLimit())
}

func (m Machine) cost(e Estimate) float64 {
	return m.share(e.Memory, e.Cores) * cmp.Or(e.Duration, guess).Seconds()
}
