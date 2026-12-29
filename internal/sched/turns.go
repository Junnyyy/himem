package sched

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"time"
)

const (
	guess   = 20 * time.Second // the run time charged at the start of a job that has none on record
	absent  = 10 * time.Minute // a waiting job or a session that is gone for this long is forgotten
	overdue = time.Hour        // a job that has waited this long goes first, whatever its tag
)

// Turns shares the Mac between sessions by start-time fair queueing. The daemon owns the
// value, saves it, and passes it to Decide in the Snapshot. The zero value is ready to use.
// Before each Decide it calls Observe, and after each start that succeeded it calls Start.
//
// The clock, tags, and costs are in seconds of the whole Mac.
type Turns struct {
	Clock    float64              // start tag of the last job that started as the head
	Finish   map[string]float64   // by session, the lowest tag that its next job can get
	Active   map[string]time.Time // by session, when it last had a job
	Jobs     map[int]Turn         // by PID
	Observed time.Time
}

// Turn is one job's part in that. A job is tagged once, when it becomes the first of its
// session to wait. A tag that moved with later use would let a session's own quick tests
// push its large build back for ever.
type Turn struct {
	Session   string
	Submitted time.Time // tells a reused PID apart
	Arrived   float64   // the clock at that time
	Tagged    bool
	Tag       float64
	Started   bool
	Rate      float64 // share of the Mac that it uses
	// Reserve is the part of the finish tag that the job is expected to use and has not used yet.
	// It goes back when the job ends early or makes no progress.
	Reserve float64
	Delayed time.Duration // run time of the short jobs that passed it
	Seen    time.Time     // in a snapshot
}

// Observe brings the turns up to date with the jobs of a snapshot. It finds arrivals and ends
// by itself. A job costs what it keeps from others, for the time in which it makes progress.
func (t *Turns) Observe(s Snapshot) {
	if !slices.ContainsFunc(s.Jobs, func(j Job) bool { return j.Waiting() || j.progressing(s.Now) }) {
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
		// Also for a job that has ended since: many end before anything else is known of them.
		t.use(&turn, turn.Rate*elapsed)
		t.Jobs[pid] = turn
	}
	first := map[string]bool{}
	for _, j := range s.Jobs {
		if old := t.Jobs[j.PID]; !old.is(j) {
			t.release(&old) // its PID has been used again
		}
		turn := t.of(j)
		turn.Seen, turn.Rate = s.Now, 0
		switch {
		case j.Waiting():
			if !first[j.Session] {
				t.tag(&turn)
			}
			first[j.Session] = true
		case j.progressing(s.Now):
			turn.Started, turn.Rate = true, s.Machine.share(j.Footprint+j.claim(s.Now), j.demand(s.Now))
		default:
			turn.Started = true
			t.release(&turn)
		}
		t.Jobs[j.PID] = turn
	}
	t.forget(s)
}

// forget drops the jobs that have ended, and later their sessions.
func (t *Turns) forget(s Snapshot) {
	for pid, turn := range t.Jobs {
		// A waiting job is also gone for a moment when the daemon restarts.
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

// Start records that a waiting job was started as decided.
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

// tagNext tags the next job of a session at once, before one that passes it can add to the finish tag.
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

// reserve raises the finish tag of the session by the expected cost of a job that starts. The
// clock at its arrival keeps a session from saving up credit while it is idle. What older jobs
// had reserved below that clock is gone, so that they cannot give it back later.
func (t *Turns) reserve(turn *Turn, cost float64) {
	below := turn.Arrived - t.Finish[turn.Session]
	for _, other := range t.Jobs {
		if other.Session == turn.Session {
			below += other.Reserve
		}
	}
	for _, pid := range slices.Sorted(maps.Keys(t.Jobs)) { // the same jobs lose it every time
		if other := t.Jobs[pid]; other.Session == turn.Session && other.Reserve > 0 && below > 0 {
			lost := min(below, other.Reserve)
			other.Reserve -= lost
			below -= lost
			t.Jobs[pid] = other
		}
	}
	turn.Reserve = cost
	t.Finish[turn.Session] = max(t.Finish[turn.Session], turn.Arrived) + cost
}

// use takes a cost from the reserve of a job, and charges its session for the rest.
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

// queue returns the waiting jobs, lowest start tag first. A job behind another of its session
// has no tag yet. It counts with the one that it would get if all before it started now. An
// endless row of new sessions could pass a job for ever, so an overdue job goes first.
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
