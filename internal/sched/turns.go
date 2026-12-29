package sched

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// guess is the run time charged at the start of a job that has none on record.
const guess = 20 * time.Second

// Turns shares the Mac between sessions by start-time fair queueing. The daemon owns the
// value, saves it, and passes it to Decide in the Snapshot. The zero value is ready to use.
// Before each Decide it calls Observe, and after each start that succeeded it calls Start.
//
// The clock, tags, and costs are in seconds of the whole Mac.
type Turns struct {
	Clock    float64            // start tag of the last job that started as the head
	Finish   map[string]float64 // by session, the lowest tag that its next job can get
	Jobs     map[int]Turn       // by PID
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
	Charged   float64       // its part of the finish tag
	Used      float64       // measured so far
	Delayed   time.Duration // run time of the short jobs that passed it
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
	elapsed := min(s.Now.Sub(t.Observed), recently) // the Mac may have slept
	t.Observed = s.Now

	for pid, turn := range t.Jobs {
		if turn.Charged > 0 && !slices.ContainsFunc(s.Jobs, func(j Job) bool { return j.PID == pid && turn.is(j) }) {
			t.Finish[turn.Session] += turn.Used - turn.Charged
			delete(t.Jobs, pid)
		}
	}
	for i, j := range s.Jobs {
		turn := t.of(j)
		switch {
		case !j.Waiting() && j.progressing(s.Now):
			held := j.Footprint + j.claim(s.Now)
			turn.Used += s.Machine.share(held, j.demand(s.Now)) * elapsed.Seconds()
			t.charge(&turn, turn.Used-turn.Charged)
		case j.Waiting() && !slices.ContainsFunc(s.Jobs[:i], func(k Job) bool { return k.Waiting() && k.Session == j.Session }):
			t.tag(&turn)
		}
		t.Jobs[j.PID] = turn
	}
}

// Start records that a waiting job was started as decided.
func (t *Turns) Start(m Machine, j Job, d Decision) {
	turn := t.of(j)
	t.tag(&turn)
	if d.Head {
		t.Clock = max(t.Clock, turn.Tag)
	}
	t.charge(&turn, m.cost(j.Estimate))
	t.Jobs[j.PID] = turn
	if head, ok := t.Jobs[d.Delays]; ok {
		head.Delayed += j.Estimate.longest()
		t.Jobs[d.Delays] = head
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

// charge raises the finish tag of the session. The clock at arrival keeps a session from
// saving up credit while it is idle.
func (t *Turns) charge(turn *Turn, cost float64) {
	if cost > 0 {
		t.Finish[turn.Session] = max(t.Finish[turn.Session], turn.Arrived) + cost
		turn.Charged += cost
	}
}

func (t Turn) is(j Job) bool { return t.Submitted.Equal(j.Submitted) }

// queue returns the waiting jobs, lowest start tag first. A job behind another of its session
// has no tag yet. It counts with the one that it would get if all before it started now.
func (t *Turns) queue(m Machine, jobs []Job) []Job {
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

func (e Estimate) longest() time.Duration { return slices.Max(e.Times[:]) }
