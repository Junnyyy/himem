package daemon

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func (s *server) roots() []mac.ID {
	var roots []mac.ID
	for _, j := range s.jobs {
		if !j.Waiting() {
			roots = append(roots, j.id())
		}
	}
	return roots
}

func (s *server) event(e mac.Event, now time.Time) bool {
	s.closeReply(e.PID)
	j := s.jobs[e.PID]
	if j != nil && e.Exec && j.Waiting() {
		j.bypass(now)
	}
	if !e.Exit {
		return j != nil && j.unscheduled
	}
	if j == nil {
		for _, parent := range s.jobs {
			if _, ok := parent.children[e.PID]; ok {
				delete(parent.children, e.PID)
				parent.delegate()
				return true
			}
		}
		return false
	}
	j.exited = true
	j.external = false
	j.delegate()
	j.exit = -1
	if e.StatusKnown {
		if e.Status.Signaled() {
			j.exit = 128 + int(e.Status.Signal())
		} else {
			j.exit = e.Status.ExitStatus()
		}
	}
	if j.Waiting() {
		s.history.Places[j.keys.Folder] = place{j.Place, now}
		s.saveHistory = true
		s.finish(j, now)
	}
	return true
}

func (s *server) finish(j *job, now time.Time) {
	delete(s.jobs, j.PID)
	if now.Equal(j.end) {
		j.log = j.logAtEnd
	}
	// What himem did not watch can raise a record, and must not lower it.
	unseen := !j.samples.last.IsZero() && now.Sub(j.samples.last) > 2*often
	j.log.Incomplete = j.samples.missed || unseen
	run := j.outcome(now, unseen, s.machine.Machine)
	s.record(j, now, run)
	if !j.Waiting() && !j.unscheduled && !j.samples.missed && j.keys.Command != "" {
		s.history.learn(j.keys, run, s.machine.Machine, now)
		s.saveHistory = true
		for _, other := range s.jobs {
			if other.Waiting() && other.keys.Command != "" {
				s.expect(other, now)
			}
		}
	}
	past := state.Past{
		PID: j.PID, Command: j.Command, Folder: j.Folder, Agent: j.Agent,
		Submitted: j.Submitted, Started: j.Started, Ended: now,
		Peak: j.Highest, Exit: j.exit, Unscheduled: j.unscheduled,
	}
	s.recent = append([]state.Past{past}, s.recent[:min(len(s.recent), 19)]...)
}

func (s *server) expect(j *job, now time.Time) {
	j.Estimate, j.High = s.history.estimate(j.keys, s.machine.Machine, now)
	j.log.Estimate = j.Estimate
}

func (j *job) outcome(now time.Time, unseen bool, m sched.Machine) sched.Run {
	run := j.samples.result(j.Job, now, j.exit == 0 && !unseen, m)
	stoppedAtPeak := !unseen && state.ToldToEnd(j.exit) && j.Settled(now)
	run.Served = j.keys.Server && (run.Clean || stoppedAtPeak)
	return run
}

func (s *server) step(now time.Time) error {
	r, err := mac.ReadMachine()
	if err != nil {
		return err
	}
	return s.advance(now, r)
}

func (s *server) advance(now time.Time, r mac.Reading) error {
	s.machine.update(now, r)
	for key, p := range s.history.Places {
		if now.Sub(p.Left) >= 10*time.Minute {
			delete(s.history.Places, key)
			s.saveHistory = true
		}
	}
	if err := s.sample(now); err != nil {
		return err
	}
	list := make([]*job, 0, len(s.jobs))
	for _, j := range s.jobs {
		list = append(list, j)
	}
	slices.SortFunc(list, func(a, b *job) int {
		if c := a.Place.Compare(b.Place); c != 0 {
			return c
		}
		return cmp.Compare(a.PID, b.PID)
	})
	granted := s.schedule(now, list)
	running := len(s.roots())
	for _, j := range list {
		if j.Waiting() {
			continue
		}
		c := &j.log
		c.Concurrent = c.Concurrent || running > 1
		c.Slowed = c.Slowed || j.Slowed
		j.logReading(r)
	}
	s.publish(now, list)
	for _, g := range granted {
		// When the caller cannot take it, it rings again and is told to run.
		if !s.send(g.pid, g.text) {
			s.closeReply(g.pid)
		}
	}
	if s.saveHistory {
		s.saveHistory = replace(s.root+"/history.json", s.history) != nil
	}
	return nil
}

func (s *server) sample(now time.Time) error {
	due := !s.next.After(now)
	needed := due
	for _, j := range s.jobs {
		needed = needed || j.exited
	}
	if !needed {
		return nil
	}
	roots := s.roots()
	var trees map[mac.ID][]mac.Usage
	if len(roots) > 0 {
		var err error
		trees, err = s.trees.Snapshot(roots)
		if err != nil {
			return err
		}
	}
	// Use wall time too. The monotonic clock can pause during system sleep.
	gap := !s.next.IsZero() && now.Round(0).Sub(s.next.Round(0)) > time.Second
	var growth sched.Bytes
	for _, j := range s.jobs {
		if j.Waiting() {
			continue
		}
		j.logReading(s.machine.last)
		tree := trees[j.id()]
		if j.exited {
			// A snapshot can straddle reparenting. An admitted child still
			// belongs to this job even while its parent link is unavailable.
			for pid, id := range j.children {
				if slices.ContainsFunc(tree, func(u mac.Usage) bool { return u.ID == id.ID }) {
					continue
				}
				if u, err := mac.ReadUsage(pid); err == nil && u.ID == id.ID {
					tree = append(tree, u)
				}
			}
		}
		if gap {
			j.samples.missed = true
			j.samples.recent = nil
			j.samples.previous, j.samples.owed = nil, nil
			j.samples.last = now
			j.Demand, j.Cores = 0, 0
		}
		if j.exited && (len(tree) == 0 || len(tree) == 1 && tree[0].ID == j.id()) {
			end := now
			if !j.end.IsZero() && !j.lives {
				end = j.end
			}
			s.finish(j, end)
			continue
		}
		old := j.Footprint
		j.samples.observe(&j.Job, now, s.machine.CPUs, tree)
		growth += max(0, j.Footprint-old)
		if j.exited {
			s.leftovers(j, now)
		}
	}
	quiet := true
	for _, j := range s.jobs {
		if !j.Waiting() && !gap && !j.samples.missed {
			j.samples.outside(j.samples.freeAtNormal-s.machine.last.FreeAtNormal, growth)
			j.samples.freeAtNormal = s.machine.last.FreeAtNormal
		}
		if j.Waiting() || j.exited || j.Delegates || now.Sub(j.ProgressAt) < resting {
			quiet = false
		}
	}

	s.next = now.Add(often)
	if quiet {
		s.next = now.Add(seldom)
	}
	for _, j := range s.jobs {
		if !j.Waiting() {
			s.startup(j, now)
		}
	}
	return nil
}

// leftovers ends a job whose own process has ended. Build tools leave idle helpers behind, which
// hold nothing back. A build in the background gets the same time as any other job.
func (s *server) leftovers(j *job, now time.Time) {
	switch {
	case j.end.IsZero(): // this interval still holds work of the command itself
		j.end, j.logAtEnd = now, j.log
	case j.samples.busy || j.Delegates:
		j.end, j.logAtEnd, j.lives = now, j.log, true
	}
	grace := often * 3 / 2
	if j.lives {
		grace = window
	}
	if now.Sub(j.end) >= grace {
		s.finish(j, j.end)
	}
}

func (s *server) startup(j *job, now time.Time) {
	for _, offset := range startup {
		if at := j.Started.Add(offset); at.After(now) && at.Before(s.next) {
			s.next = at
			break
		}
	}
}

func (s *server) snapshot(now time.Time, list []*job) sched.Snapshot {
	snap := sched.Snapshot{Now: now, Machine: s.machine.Machine}
	for _, j := range list {
		if j.Waiting() {
			if _, connected := s.replies[j.PID]; !connected {
				continue
			}
		}
		if j.unscheduled && j.Demand < .1 {
			continue
		}
		item := j.placed()
		if j.unscheduled {
			item.Estimate.Cores = item.Demand
		}
		snap.Jobs = append(snap.Jobs, item)
	}
	return snap
}

// placed is the job as the scheduler sees it, with the place that a retry keeps.
func (j *job) placed() sched.Job {
	placed := j.Job.Job
	placed.Submitted = j.Place
	return placed
}

type grant struct {
	pid  int
	text string
}

// schedule decides, and tells the callers that wait. The caller of schedule publishes the state
// before it sends the grants, so a daemon that dies in between leaves no job that nobody knows.
func (s *server) schedule(now time.Time, list []*job) (granted []grant) {
	snap := s.snapshot(now, list)
	s.turns.Observe(snap)
	snap.Turns = s.turns
	plan := sched.Decide(snap)
	count := 0
	for _, d := range plan {
		if !d.Start {
			count++
		}
	}
	running := len(list) - len(plan)
	for _, d := range plan {
		j := s.jobs[d.PID]
		j.Decision = d
		waited := now.Sub(j.Submitted)

		if d.Start {
			line := startText(j.Command, d.Reason, waited, j.queued, s.machine.MemoryShort, s.machine.busy, running == 0)
			reply := "run\n"
			if line != "" {
				reply = "say " + line + "\n" + reply
			}
			granted = append(granted, grant{j.PID, reply})
			s.turns.Start(s.machine.Machine, j.placed(), d)
			j.Started, j.GrewAt, j.ProgressAt = now, now, now
			j.samples.freeAtNormal = s.machine.last.FreeAtNormal
			s.startup(j, now)
			running++
			continue
		}
		j.log.Reason = d.Reason
		if !j.notice.After(now) {
			for _, line := range queueText(j.Command, d, count, waited, !j.queued) {
				s.send(j.PID, "say "+line+"\n")
			}
			j.queued = true
			j.notice = j.Submitted.Add(nextNotice(waited))
			j.sent = now
		} else if now.Sub(j.sent) >= 30*time.Second {
			s.send(j.PID, caller.Greeting)
			j.sent = now
		}
	}
	if count > 0 && s.next.After(now.Add(often)) {
		s.next = now.Add(often)
	}
	return granted
}

func (s *server) publish(now time.Time, list []*job) {
	out := state.State{
		Version: state.Version, Updated: now, Machine: s.machine.Machine, Turns: s.turns,
		Pressure: s.machine.last.Pressure, Thermal: s.machine.last.Thermal,
		ForAgents: sched.Room(s.snapshot(now, list)), Recent: s.recent,
	}
	for _, j := range list {
		out.Jobs = append(out.Jobs, j.Job)
	}
	_ = replace(s.root+"/state.json", out) // a full disk must not keep commands waiting
}

func (s *server) restore() {
	var saved state.State
	if !readJSON(s.root+"/state.json", &saved) || saved.Version != state.Version {
		return
	}
	if saved.Turns.Jobs != nil && saved.Turns.Finish != nil {
		s.turns = saved.Turns
	}
	s.recent = saved.Recent[:min(20, len(saved.Recent))]
	now := time.Now()
	for _, old := range saved.Jobs {
		u, err := mac.ReadUsage(old.PID)
		if err != nil || u.Start != old.ProcessStart || old.PID <= 1 || mac.Watch(s.kq, old.PID) != nil {
			continue
		}
		// The clock can have gone back since. A time in the future would count as progress.
		for _, at := range []*time.Time{&old.Submitted, &old.Place, &old.Started, &old.GrewAt, &old.ProgressAt} {
			if at.After(now) {
				*at = now
			}
		}
		j := &job{Job: old, notice: old.Submitted.Add(time.Second)}
		// Which child it handed work to is not saved, so it counts as delegating until it ends.
		j.external = old.Delegates || caller.External(strings.Fields(old.Command + " -")[0])
		j.samples.missed = true
		j.log.Estimate = j.Estimate
		j.log.Family, _, _ = strings.Cut(j.Command, " ")
		j.samples.growthBase = old.Highest
		if old.Unscheduled() {
			j.unscheduled, j.external = true, false
		}
		j.delegate()
		s.jobs[j.PID] = j
	}
}
