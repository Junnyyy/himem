package sched

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func randomSnapshot(r *rand.Rand) Snapshot {
	pick := func(d ...time.Duration) time.Duration { return d[r.IntN(len(d))] }
	size := func(b ...Bytes) Bytes { return b[r.IntN(len(b))] }
	s := Snapshot{Now: now, Machine: Machine{
		CPUs: 10, RAM: 16 * GiB, Free: Bytes(r.Int64N(int64(12 * GiB))),
		MemoryShort: r.IntN(4) == 0, Hot: r.IntN(4) == 0,
	}}
	for range r.IntN(12) {
		j := Job{
			Session:   []string{"a", "b", "c"}[r.IntN(3)],
			Submitted: now.Add(-pick(0, time.Second, 59*time.Second, time.Minute, 179*time.Second, 3*time.Minute, 10*time.Minute, time.Hour)),
			Estimate: Estimate{
				Memory:   3 * GiB,
				Cores:    []float64{0, 0.2, 1, 2, 7.5, 12}[r.IntN(6)],
				Duration: pick(0, time.Second, 9*time.Second, 10*time.Second, time.Minute, 5*time.Minute),
			},
		}
		if high := size(0, 45*MiB, 100*MiB, 256*MiB, GiB, 6*GiB, 20*GiB); high > 0 {
			j.Estimate.Memory = high * Bytes(3+r.IntN(2)) / 4
			j.Estimate.Most = high
			often(j.Estimate.Duration)(&j)
			if r.IntN(3) == 0 {
				knownByFamily(&j)
				j.Estimate.Times = [keptRuns]time.Duration{}
			}
		}
		if r.IntN(2) == 0 {
			age := min(now.Sub(j.Submitted), pick(0, 5*time.Second, 15*time.Second, time.Minute, 2*time.Minute, time.Hour))
			j.Started = now.Add(-age)
			j.Footprint = size(0, 40*MiB, 300*MiB, GiB, 4*GiB)
			j.GrewAt = now.Add(-min(age, pick(0, 59*time.Second, 90*time.Second, time.Hour)))
			j.ProgressAt = now.Add(-min(age, pick(0, 14*time.Second, 15*time.Second, time.Hour)))
			j.Demand = []float64{0, 0.1, 0.9, 1, 6}[r.IntN(5)]
		}
		s.Jobs = append(s.Jobs, j)
	}
	slices.SortStableFunc(s.Jobs, func(a, b Job) int { return a.Submitted.Compare(b.Submitted) })
	for i := range s.Jobs {
		s.Jobs[i].PID = i + 1
	}
	s.Turns.Observe(s)
	for session := range s.Turns.Finish {
		s.Turns.Finish[session] = 100 * r.Float64()
	}
	return s
}

func TestPropertiesOfRandomSnapshots(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[Reason]int{}
	snapshots := 100_000
	if testing.Short() {
		snapshots = 20_000
	}
	for range snapshots {
		s := randomSnapshot(r)
		jobs := slices.Clone(s.Jobs)
		finish := maps.Clone(s.Turns.Finish)
		active := maps.Clone(s.Turns.Active)
		turns := maps.Clone(s.Turns.Jobs)
		verdicts := Decide(s)
		for _, d := range verdicts {
			seen[d.Reason]++
		}
		if broken := brokenProperty(s, verdicts); broken != "" {
			t.Fatalf("%s\nmachine %+v\njobs %+v\nverdicts %+v", broken, s.Machine, s.Jobs, verdicts)
		}
		if !slices.Equal(jobs, s.Jobs) || !maps.Equal(finish, s.Turns.Finish) ||
			!maps.Equal(active, s.Turns.Active) || !maps.Equal(turns, s.Turns.Jobs) {
			t.Fatal("Decide changed its input")
		}
	}
	for _, why := range []Reason{Fits, Alone, Settled, Small, Early, NeedsMemory, NeedsApps, NeedsCores, TooHot, MemoryShort, Behind} {
		if seen[why] < 100 {
			t.Errorf("reason %q came up %d times, so the snapshots do not exercise it", why, seen[why])
		}
	}
}

func outgrew(m Machine) func(Job) bool {
	size := m.laneSize()
	return func(j Job) bool {
		return !j.Waiting() && j.settledFor(m, now) < 0 && j.Estimate.Most > 0 && j.Estimate.Most <= size && j.Footprint > size
	}
}

func laneStopsHead(s Snapshot, verdicts []Decision) bool {
	const footprint = 40 * MiB
	laneInUse := slices.ContainsFunc(s.Jobs, func(j Job) bool {
		return !j.Waiting() && j.Estimate.Most > 0 && max(j.Estimate.Most, j.Footprint) <= s.Machine.RAM/64
	})
	if len(verdicts) == 0 || !verdicts[0].Start || verdicts[0].Reason == Small || laneInUse || s.Machine.Free < s.Machine.floor()+footprint {
		return false
	}
	with := s
	with.Machine.Free -= footprint
	with.Jobs = append(slices.Clone(s.Jobs), runs(len(s.Jobs)+1, time.Second, small, holds(footprint)))
	return !Decide(with)[0].Start
}

func brokenProperty(s Snapshot, verdicts []Decision) string {
	if again := Decide(s); (again == nil) != (verdicts == nil) || !slices.Equal(again, verdicts) {
		return "the same snapshot gets the same verdicts"
	}
	progress := slices.ContainsFunc(s.Jobs, func(j Job) bool { return !j.Waiting() && j.progressing(s.Machine, s.Now) })
	if len(verdicts) > 0 && !progress && !verdicts[0].Start {
		return "the head starts when nothing makes progress"
	}
	if len(verdicts) > 0 && verdicts[0].Start {
		more := s
		more.Machine.Free += GiB
		if !Decide(more)[0].Start {
			return "more free memory does not stop the head"
		}
	}

	if laneStopsHead(s, verdicts) {
		return "a small job never stops a head that starts without the lane"
	}

	seen := map[int]bool{}
	last := map[string]int{}
	for _, d := range verdicts {
		j := s.Jobs[d.PID-1]
		if !j.Waiting() || seen[d.PID] {
			return "only waiting jobs get a verdict, and only one"
		}
		if d.PID < last[j.Session] {
			return "the commands of a session stay in order of arrival"
		}
		seen[d.PID], last[j.Session] = true, d.PID
	}
	if slices.ContainsFunc(s.Jobs, func(j Job) bool { return j.Waiting() && !seen[j.PID] }) {
		return "every waiting job gets a verdict"
	}

	var head *Job
	position, byRule2 := 0, false
	var lanePeak Bytes
	var laneCores float64
	for _, d := range verdicts {
		j := s.Jobs[d.PID-1]
		if !d.Start {
			position++
			if head == nil {
				head = &j
			}
			if d.Position != position || d.Wait < 0 {
				return "positions are 1 to n in queue order"
			}
			continue
		}
		switch {
		case d.Head != (head == nil):
			return "a job starts as the head when none before it is blocked"
		case d.Position != 0 || d.Wait != 0:
			return "a job that starts has no position and no wait"
		case head != nil && d.Reason != Small && j.Estimate.longest() == 0:
			return "an unknown command never passes the head"
		case (s.Machine.MemoryShort || s.Machine.Hot) && (d.Reason == Fits || d.Reason == Early):
			return "nothing fits while memory is short or the Mac is hot"
		case d.Reason == Alone && progress:
			return "alone means that no job makes progress"
		case d.Reason == Settled && !progress:
			return "settled means that a job still makes progress"
		}
		if d.Reason == Small {
			lanePeak += j.Estimate.Most
			laneCores += j.Estimate.Cores
		}
		if lanePeak > s.Machine.RAM/64 || laneCores > 2 {
			return "small jobs stay inside their lane"
		}
		if d.Reason == Small && slices.ContainsFunc(s.Jobs, outgrew(s.Machine)) {
			return "no small job starts while one has outgrown the lane"
		}
		progress = true
		byRule2 = byRule2 || d.Reason == Alone || d.Reason == Settled
	}
	if byRule2 {
		return ""
	}

	then := s
	then.Jobs = slices.Clone(s.Jobs)
	for _, d := range verdicts {
		if d.Start {
			then.Jobs[d.PID-1].Started = s.Now
		}
	}
	if Room(then) < min(Room(s), 0)-2*s.Machine.RAM/64 {
		return "only the lane may take more than the room"
	}
	return ""
}
