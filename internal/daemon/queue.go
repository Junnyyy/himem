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
				return parent.exited
			}
		}
		return false
	}
	j.exited = true
	j.exit = -1
	if e.StatusKnown {
		if e.Status.Signaled() {
			j.exit = 128 + int(e.Status.Signal())
		} else {
			j.exit = e.Status.ExitStatus()
		}
	}
	if j.Waiting() {
		s.history.Places[j.keys.Folder] = place{j.Submitted, now}
		s.saveHistory = true
		s.finish(j, now)
	}
	return true
}

func (s *server) finish(j *job, now time.Time) {
	delete(s.jobs, j.PID)
	s.record(j, now)
	if !j.Waiting() && !j.unscheduled && !j.samples.missed && j.keys.Command != "" {
		run := j.samples.result(j.Job, now, j.exit == 0, s.machine.Machine)
		s.history.learn(j.keys, run, s.machine.Machine, now)
		s.saveHistory = true
	}
	past := state.Past{
		PID: j.PID, Command: j.Command, Folder: j.Folder, Agent: j.Agent,
		Submitted: j.Submitted, Started: j.Started, Ended: now,
		Peak: j.Highest, Exit: j.exit, Unscheduled: j.unscheduled,
	}
	s.recent = append([]state.Past{past}, s.recent[:min(len(s.recent), 19)]...)
}

func (s *server) step(now time.Time) error {
	r, err := mac.ReadMachine()
	if err != nil {
		return err
	}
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
		if c := a.Submitted.Compare(b.Submitted); c != 0 {
			return c
		}
		return cmp.Compare(a.PID, b.PID)
	})
	s.schedule(now, list)
	running := len(s.roots())
	for _, j := range list {
		if j.Waiting() {
			continue
		}
		c := &j.calibration
		c.Concurrent = c.Concurrent || running > 1
		c.Pressure = max(c.Pressure, r.Pressure)
		c.Thermal = max(c.Thermal, r.Thermal)
	}
	if s.saveHistory {
		s.saveHistory = replace(s.root+"/history.json", s.history) != nil
	}
	s.publish(now, list)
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
		tree := trees[j.id()]
		if j.exited {
			// A snapshot can straddle reparenting. An admitted child still
			// belongs to this job even while its parent link is unavailable.
			for pid, id := range j.children {
				if slices.ContainsFunc(tree, func(u mac.Usage) bool { return u.ID == id }) {
					continue
				}
				if u, err := mac.ReadUsage(pid); err == nil && u.ID == id {
					tree = append(tree, u)
				}
			}
		}
		if gap {
			j.samples.missed = true
			j.samples.recent = nil
			j.samples.previous = nil
			j.samples.last = now
			j.Demand, j.Cores = 0, 0
		}
		if j.exited && (len(tree) == 0 || len(tree) == 1 && tree[0].ID == j.id()) {
			s.finish(j, now)
			continue
		}
		old := j.Footprint
		j.samples.observe(&j.Job, now, tree)
		growth += max(0, j.Footprint-old)
		if j.exited && now.Sub(j.ProgressAt) >= window {
			s.finish(j, now)
		}
	}
	quiet := true
	for _, j := range s.jobs {
		if !j.Waiting() && !gap && !j.samples.missed {
			j.samples.outside(j.samples.free-s.machine.Free, growth)
			j.samples.free = s.machine.Free
		}
		if j.Waiting() || j.Delegates || now.Sub(j.ProgressAt) < window {
			quiet = false
		}
	}

	s.next = now.Add(2 * time.Second)
	if quiet {
		s.next = now.Add(30 * time.Second)
	}
	for _, j := range s.jobs {
		if !j.Waiting() {
			s.startup(j, now)
		}
	}
	return nil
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
		item := j.Job.Job
		if j.unscheduled {
			item.Estimate.Cores = item.Demand
		}
		snap.Jobs = append(snap.Jobs, item)
	}
	return snap
}

func (s *server) schedule(now time.Time, list []*job) {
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
			if !s.send(j.PID, reply) {
				s.closeReply(j.PID)
				continue
			}
			s.turns.Start(s.machine.Machine, j.Job.Job, d)
			j.Started, j.GrewAt, j.ProgressAt = now, now, now
			j.samples.free = s.machine.Free
			s.startup(j, now)
			running++
		} else if !j.notice.After(now) {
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
	if count > 0 && s.next.After(now.Add(2*time.Second)) {
		s.next = now.Add(2 * time.Second)
	}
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
	replace(s.root+"/state.json", out)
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
	for _, old := range saved.Jobs {
		u, err := mac.ReadUsage(old.PID)
		if err != nil || u.Start != old.ProcessStart || old.PID <= 1 || mac.Watch(s.kq, old.PID) != nil {
			continue
		}
		j := &job{Job: old, notice: old.Submitted.Add(time.Second)}
		j.samples.missed = true
		j.calibration.Estimate = j.Estimate
		j.calibration.Family, _, _ = strings.Cut(j.Command, " ")
		j.samples.growthBase = old.Highest
		if !j.Waiting() && old.Estimate.Memory == 0 && !old.Decision.Start {
			j.unscheduled = true
		}
		s.jobs[j.PID] = j
	}
}
