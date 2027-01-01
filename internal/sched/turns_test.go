package sched

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

// mac runs jobs under Decide the way the daemon does, with one reading per second.
type mac struct {
	Snapshot
	length map[int]time.Duration
	order  []int // PIDs as they started
}

func newMac(free Bytes) *mac {
	return &mac{Snapshot: Snapshot{Now: now, Machine: withFree(air, free)}, length: map[int]time.Duration{}}
}

// submit adds a command that takes length and is expected to take usual, or an unknown time.
func (m *mac) submit(session string, memory Bytes, usual, length time.Duration) int {
	pid := len(m.length) + 1
	m.length[pid] = length
	j := Job{PID: pid, Session: session, Submitted: m.Now}
	j.Estimate = Estimate{Memory: memory, Most: memory, Cores: 1, Duration: usual}
	j.Estimate.Times = [keptRuns]time.Duration{usual, usual}
	m.Jobs = append(m.Jobs, j)
	return pid
}

func (m *mac) second() {
	m.Jobs = slices.DeleteFunc(m.Jobs, func(j Job) bool { return !j.Waiting() && m.Now.Sub(j.Started) >= m.length[j.PID] })
	for i, j := range m.Jobs {
		if !j.Waiting() {
			m.Jobs[i].ProgressAt, m.Jobs[i].Demand = m.Now, j.Estimate.Cores
		}
	}
	m.Turns.Observe(m.Snapshot)
	for _, d := range Decide(m.Snapshot) {
		if d.Start {
			i := slices.IndexFunc(m.Jobs, func(j Job) bool { return j.PID == d.PID })
			m.Turns.Start(m.Machine, m.Jobs[i], d)
			m.Jobs[i].Started = m.Now
			m.order = append(m.order, d.PID)
		}
	}
	m.Now = m.Now.Add(time.Second)
}

func (m *mac) run(d time.Duration) {
	for range int(d.Seconds()) {
		m.second()
	}
}

// oneBuild is the memory of a build on a Mac that has room for one at a time.
const oneBuild = 4 * GiB

func (m *mac) burst(session string, n int, usual, length time.Duration) {
	for range n {
		m.submit(session, oneBuild, usual, length)
	}
}

func TestASingleCommandDoesNotWaitForABurst(t *testing.T) {
	for _, late := range []time.Duration{time.Second, 60 * time.Second} {
		m := newMac(5 * GiB)
		m.burst("burst", 5, 100*time.Second, 100*time.Second)
		m.run(late)
		single := m.submit("single", oneBuild, 100*time.Second, 100*time.Second)
		m.run(10 * time.Minute)
		if m.order[1] != single {
			t.Errorf("a command that came %v later started as %v", late, m.order)
		}
	}
}

func TestSessionsTakeTurnsByCostNotByCount(t *testing.T) {
	m := newMac(5 * GiB)
	m.burst("long", 4, 100*time.Second, 100*time.Second)
	m.burst("short", 12, 25*time.Second, 25*time.Second)
	m.run(8 * time.Minute)
	long := 0
	for _, pid := range m.order {
		if pid <= 4 {
			long++
		}
	}
	if short := len(m.order) - long; long < 2 || short < 7 {
		t.Errorf("in 8 minutes %d long and %d short commands started: %v", long, short, m.order)
	}
}

func TestASessionPaysForWhatItUses(t *testing.T) {
	for _, c := range []struct {
		name             string
		expected, length time.Duration // of session "wrong"
		fewest, most     int           // of its starts in 12 minutes
	}{
		{"longer than expected", 10 * time.Second, 100 * time.Second, 3, 5},
		{"shorter than expected", 300 * time.Second, 10 * time.Second, 15, 36},
	} {
		m := newMac(5 * GiB)
		m.burst("wrong", 50, c.expected, c.length)
		m.burst("right", 80, 10*time.Second, 10*time.Second)
		m.run(12 * time.Minute)
		starts := 0
		for _, pid := range m.order {
			if pid <= 50 {
				starts++
			}
		}
		if starts < c.fewest || starts > c.most {
			t.Errorf("%s: %d starts, want %d to %d", c.name, starts, c.fewest, c.most)
		}
	}
}

func TestARunningJobIsChargedBeyondItsExpectedTime(t *testing.T) {
	m := newMac(5 * GiB)
	m.submit("a", oneBuild, 10*time.Second, time.Hour)
	m.run(10 * time.Second)
	before := m.Turns.Finish["a"]
	m.run(90 * time.Second)
	if after := m.Turns.Finish["a"]; after < 5*before {
		t.Errorf("finish tag %.1f after 10 s and %.1f after 100 s", before, after)
	}
}

func TestAnIdleSessionSavesUpNoCredit(t *testing.T) {
	m := newMac(5 * GiB)
	m.submit("back", oneBuild, 10*time.Second, 10*time.Second)
	m.burst("busy", 40, 20*time.Second, 20*time.Second)
	m.run(10 * time.Minute)
	started := len(m.order)
	for range 5 {
		m.submit("back", oneBuild, 20*time.Second, 20*time.Second)
	}
	m.run(2 * time.Minute)
	back := 0
	for _, pid := range m.order[started:] {
		if pid > 41 {
			back++
		}
	}
	if back > 4 {
		t.Errorf("after ten idle minutes the session got %d of the next %d starts", back, len(m.order)-started)
	}
}

// The trap that PBS documents for fair share with a reservation: small jobs raise the use of
// their owner, which pushes the owner's own large job back.
func TestLaterCommandsOfASessionDoNotDelayItsEarlierOnes(t *testing.T) {
	startsAfter := func(quick int) int {
		m := newMac(6 * GiB) // room for a build, and for a few quick tests beside it
		m.burst("other", 40, 30*time.Second, 30*time.Second)
		m.submit("mine", oneBuild, 2*time.Minute, 2*time.Minute)
		large := m.submit("mine", oneBuild, 2*time.Minute, 2*time.Minute)
		for range quick {
			m.submit("mine", GiB/2, 5*time.Second, 5*time.Second)
			m.Jobs[len(m.Jobs)-1].Estimate.Times = [keptRuns]time.Duration{5 * time.Second, 5 * time.Second}
		}
		m.run(20 * time.Minute)
		builds := 0
		for _, pid := range m.order {
			if pid == large {
				break
			}
			if pid <= 40 {
				builds++
			}
		}
		return builds
	}
	if without, with := startsAfter(0), startsAfter(60); with > without {
		t.Errorf("%d other builds go before the large one, and %d when quick tests are behind it", without, with)
	}
}

func TestTheQueueKeepsTheOrderOfASession(t *testing.T) {
	m := newMac(5 * GiB)
	m.burst("early", 1, 5*time.Minute, 10*time.Second) // its end gives most of the charge back
	m.burst("early", 3, 5*time.Second, 5*time.Second)
	m.burst("other", 40, 10*time.Second, 10*time.Second)
	for range 600 {
		m.second()
		m.Turns.Observe(m.Snapshot)
		last := 0
		for _, d := range Decide(m.Snapshot) {
			if d.PID <= 4 {
				if d.PID < last {
					t.Fatalf("command %d is behind command %d", d.PID, last)
				}
				last = d.PID
			}
		}
	}
}

func TestAnIdleServerCostsItsSessionNothing(t *testing.T) {
	var turns Turns
	server := runs(1, time.Hour, stopped(time.Minute))
	server.Session = "a"
	busy := runs(2, time.Hour)
	busy.Session = "b"
	s := Snapshot{Now: now, Machine: air, Jobs: []Job{server, busy}}
	for range 100 {
		turns.Observe(s)
		s.Now = s.Now.Add(2 * time.Second)
		s.Jobs[1].ProgressAt = s.Now
	}
	if turns.Finish["a"] != 0 || turns.Finish["b"] == 0 {
		t.Errorf("%v", turns.Finish)
	}
}

func TestSleepCostsNothing(t *testing.T) {
	m := newMac(5 * GiB)
	m.submit("a", oneBuild, 10*time.Second, 10*time.Hour)
	m.run(time.Minute)
	before := m.Turns.Finish["a"]
	m.Now = m.Now.Add(8 * time.Hour)
	m.run(2 * time.Second)
	if after := m.Turns.Finish["a"]; after > 2*before {
		t.Errorf("finish tag %.1f before the Mac slept and %.1f after", before, after)
	}
}

func TestAReusedPIDIsANewJob(t *testing.T) {
	var turns Turns
	old := runs(7, time.Minute)
	old.Session = "old"
	turns.Observe(Snapshot{Now: now, Machine: air, Jobs: []Job{old}})
	reused := waits(7, 0)
	reused.Session, reused.Submitted = "new", now.Add(time.Second)
	turns.Observe(Snapshot{Now: now.Add(time.Second), Machine: air, Jobs: []Job{reused}})
	if got := turns.Jobs[7]; got.Session != "new" || got.Started {
		t.Errorf("%+v", got)
	}
}

func TestTurnsResetWhenNothingMoves(t *testing.T) {
	m := newMac(5 * GiB)
	m.burst("a", 2, 10*time.Second, 10*time.Second)
	m.run(time.Minute)
	if m.Turns.Clock != 0 || len(m.Turns.Finish) != 0 || len(m.Turns.Jobs) != 0 {
		t.Errorf("%+v", m.Turns)
	}
}

// Four sessions always have two commands waiting. Some fit only on an empty Mac, and none
// takes the time that is expected of it. The longest wait is about an hour, and it is no longer
// after 16 hours than after one.
func TestNoCommandWaitsForEver(t *testing.T) {
	for seed := range uint64(10) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 0))
			m := newMac(5 * GiB)
			for range 4 * 3600 {
				for i := range 4 {
					session := strconv.Itoa(i)
					waiting := 0
					for _, j := range m.Jobs {
						if j.Session == session && j.Waiting() {
							waiting++
						}
					}
					for range 2 - waiting {
						length := time.Duration(1+r.IntN(10*(1+20*(i%2)))) * time.Second
						expected := time.Duration(float64(length) * math.Exp2(4*r.Float64()-2)).Round(time.Second)
						m.submit(session, Bytes(1+r.IntN(7))*GiB, expected, length)
					}
				}
				m.second()
				for _, j := range m.Jobs {
					if waited := m.Now.Sub(j.Submitted); j.Waiting() && waited > 90*time.Minute {
						t.Fatalf("seed %d: session %s has waited %v for %d GiB", seed, j.Session, waited, j.Estimate.Memory/GiB)
					}
				}
			}
		})
	}
}

func TestTheReasonNamesTheOtherSession(t *testing.T) {
	m := newMac(5 * GiB)
	m.burst("burst", 3, 100*time.Second, 100*time.Second)
	m.run(time.Second)
	m.submit("single", oneBuild, 0, time.Minute)
	m.Machine.Free = oneBuild + GiB/2 // the head does not fit, and the next one would
	m.Jobs[1].Estimate.Memory = GiB
	m.Jobs[0].Estimate.Memory = 0
	m.Turns.Observe(m.Snapshot)
	got := Decide(m.Snapshot)
	if got[0].PID != 4 || got[1].PID != 2 || got[1].Reason != NotItsTurn {
		t.Errorf("%+v", got)
	}
}

// The daemon sees a command 50 ms after its start at the earliest, so many end unseen. Each
// end comes with the next arrival.
func TestCommandsThatEndUnseenStillCost(t *testing.T) {
	const unseen = 40 * time.Millisecond
	m := newMac(5 * GiB)
	m.submit("b", oneBuild, 2*time.Second, 2*time.Second)
	m.second()
	b := m.submit("b", oneBuild, 2*time.Second, 2*time.Second)
	m.submit("a", oneBuild, unseen, unseen)
	m.second()
	m.second()
	m.Now = m.Jobs[1].Started
	for range 1000 {
		m.Now = m.Now.Add(unseen)
		m.Jobs = m.Jobs[:1]
		m.submit("a", oneBuild, unseen, unseen)
		m.Turns.Observe(m.Snapshot)
		d := Decide(m.Snapshot)[0]
		if d.PID == b {
			return
		}
		m.Turns.Start(m.Machine, m.Jobs[1], d)
		m.Jobs[1].Started = m.Now
	}
	t.Error("a thousand short commands of one session went before the other's build")
}

func TestTheNextCommandIsTaggedBeforeOneThatPassesIt(t *testing.T) {
	m := newMac(6 * GiB)
	m.submit("a", oneBuild, 15*time.Second, 15*time.Second)
	next := m.submit("a", oneBuild, 15*time.Second, 15*time.Second)
	m.submit("a", GiB, 9*time.Second, 9*time.Second)
	m.submit("b", oneBuild, time.Minute, time.Minute)
	m.second()
	if len(m.order) != 2 || m.order[1] != 3 {
		t.Fatalf("started %v", m.order)
	}
	if got, want := m.Turns.Jobs[next].Tag, m.Machine.cost(m.Jobs[0].Estimate); got != want {
		t.Errorf("tag %.1f, want %.1f, the cost of the first command", got, want)
	}
}

func TestAServerGivesBackWhatItDidNotUse(t *testing.T) {
	m := newMac(8 * GiB)
	m.submit("server", 3*GiB, 5*time.Minute, time.Hour)
	m.submit("busy", oneBuild, 5*time.Minute, time.Hour)
	m.second()
	for range 20 { // the server is idle
		m.Jobs[1].ProgressAt = m.Now
		m.Turns.Observe(m.Snapshot)
		m.Now = m.Now.Add(time.Second)
	}
	if got, most := m.Turns.Finish["server"], 16*m.Machine.cost(Estimate{Memory: 3 * GiB, Duration: time.Second}); got > most {
		t.Errorf("finish tag %.1f after 15 s of grace, want at most %.1f", got, most)
	}
}

func TestAnEarlyEndDoesNotPayForANewerCommand(t *testing.T) {
	m := newMac(15 * GiB)
	m.Turns = Turns{Finish: map[string]float64{"b": 10}, Jobs: map[int]Turn{}}
	m.submit("a", oneBuild, 15*time.Second, 2*time.Second)
	m.submit("b", oneBuild, time.Minute, time.Minute)
	m.second() // moves the clock to 10
	m.submit("a", oneBuild, 15*time.Second, 15*time.Second)
	m.run(2 * time.Second) // the first one ends
	if got, want := m.Turns.Finish["a"], 10+m.Machine.cost(m.Jobs[1].Estimate); got < want {
		t.Errorf("finish tag %.2f, want at least %.2f", got, want)
	}
}

func TestAClockSetBackCostsNothing(t *testing.T) {
	m := newMac(5 * GiB)
	m.burst("a", 1, time.Minute, time.Hour)
	m.burst("b", 1, time.Minute, time.Hour)
	m.run(2 * time.Second)
	before := m.Turns.Finish["a"]
	m.Now = m.Now.Add(-time.Hour)
	m.Turns.Observe(m.Snapshot)
	if after := m.Turns.Finish["a"]; after != before {
		t.Errorf("finish tag %.2f before and %.2f after", before, after)
	}
}

func TestTurnsForgetSessionsThatLeft(t *testing.T) {
	watcher := runs(1, time.Hour, demands(0.3))
	watcher.Session = "watcher"
	s := Snapshot{Now: now, Machine: air, Jobs: []Job{watcher}}
	for i := range 48 {
		ends, cancelled := waits(2+2*i, 0), waits(3+2*i, 0)
		ends.Session, cancelled.Session = strconv.Itoa(i), strconv.Itoa(i)
		ends.Submitted, cancelled.Submitted = s.Now, s.Now
		s.Jobs = append(s.Jobs[:1], ends, cancelled)
		s.Jobs[0].ProgressAt = s.Now
		s.Turns.Observe(s)
		s.Turns.Start(s.Machine, ends, Decision{PID: ends.PID, Start: true, Head: true})
		s.Now = s.Now.Add(time.Hour)
	}
	s.Jobs = s.Jobs[:1]
	s.Jobs[0].ProgressAt = s.Now
	s.Turns.Observe(s)
	if len(s.Turns.Jobs) != 1 || len(s.Turns.Finish) > 1 || len(s.Turns.Active) != 1 {
		t.Errorf("jobs %v, sessions %v and %v are left", s.Turns.Jobs, s.Turns.Finish, s.Turns.Active)
	}
}

// Each command comes from a session that himem has never seen, as from a script that starts agents.
func TestNewSessionsDoNotPassForEver(t *testing.T) {
	m := newMac(5 * GiB)
	m.burst("mine", 2, time.Minute, time.Minute)
	m.second()
	for i := range 4 * 360 {
		m.submit("new"+strconv.Itoa(i), oneBuild, 10*time.Second, 10*time.Second)
		m.run(10 * time.Second)
		if slices.Contains(m.order, 2) {
			return
		}
	}
	t.Error("a command still waits after 4 hours")
}

// The time counts from its last command, also when that one was stopped while it waited.
func TestAStoppedCommandDoesNotKeepItsSession(t *testing.T) {
	watcher := runs(1, time.Hour, demands(0.3))
	stopped := waits(2, 0)
	watcher.Session, stopped.Session = "watcher", "a"
	s := Snapshot{Now: now, Machine: air, Jobs: []Job{watcher, stopped}}
	s.Jobs[0].ProgressAt = s.Now
	s.Turns.Observe(s)
	s.Turns.Finish["a"] = 100
	s.Jobs = s.Jobs[:1]
	for range 11 {
		s.Now = s.Now.Add(time.Minute)
		s.Jobs[0].ProgressAt = s.Now
		s.Turns.Observe(s)
	}
	if finish, ok := s.Turns.Finish["a"]; ok {
		t.Errorf("11 minutes later its finish tag is still %.0f", finish)
	}
}

func TestTheSameJobsLoseTheirReserve(t *testing.T) {
	outcomes := map[float64]bool{}
	for range 64 {
		turns := Turns{Clock: 5, Finish: map[string]float64{"a": 10}, Jobs: map[int]Turn{
			1: {Session: "a", Reserve: 2}, 2: {Session: "a", Reserve: 4}, 3: {Session: "a", Reserve: 4},
		}}
		late := Turn{Session: "a", Arrived: 3}
		turns.reserve(&late, 1)
		outcomes[turns.Jobs[1].Reserve] = true
	}
	if len(outcomes) != 1 {
		t.Errorf("the reserve of job 1 can be any of %v", outcomes)
	}
}
