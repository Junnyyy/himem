package sched

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

// randomSnapshot draws from values that sit on and beside the limits of the rules.
func randomSnapshot(r *rand.Rand) Snapshot {
	pick := func(d ...time.Duration) time.Duration { return d[r.IntN(len(d))] }
	size := func(b ...Bytes) Bytes { return b[r.IntN(len(b))] }
	s := Snapshot{Now: now, Machine: Machine{
		CPUs: 10, RAM: 16 * GiB, Free: Bytes(r.Int64N(int64(12 * GiB))),
		MemoryShort: r.IntN(4) == 0, Hot: r.IntN(4) == 0,
	}}
	for range r.IntN(12) {
		j := Job{
			Submitted: now.Add(-pick(0, time.Second, 59*time.Second, time.Minute, 179*time.Second, 3*time.Minute, 10*time.Minute, time.Hour)),
			Estimate: Estimate{
				Memory:   3 * GiB,
				Cores:    []float64{0, 0.2, 1, 2, 7.5, 12}[r.IntN(6)],
				Duration: pick(0, time.Second, 9*time.Second, 10*time.Second, time.Minute, 5*time.Minute),
			},
			High: size(0, 45*MiB, 100*MiB, 256*MiB, GiB, 6*GiB, 20*GiB),
		}
		if j.High > 0 {
			j.Estimate.Memory = margin(j.High / Bytes(1+r.IntN(2))) // a command that was cheap lately counts half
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
	return s
}

func TestPropertiesOfRandomSnapshots(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[Reason]int{}
	for range 100_000 {
		s := randomSnapshot(r)
		before := slices.Clone(s.Jobs)
		verdicts := Decide(s)
		for _, d := range verdicts {
			seen[d.Reason]++
		}
		if broken := brokenProperty(s, verdicts); broken != "" {
			t.Fatalf("%s\nmachine %+v\njobs %+v\nverdicts %+v", broken, s.Machine, s.Jobs, verdicts)
		}
		if !reflect.DeepEqual(before, s.Jobs) {
			t.Fatal("Decide changed its input")
		}
	}
	for _, why := range []Reason{Fits, Alone, Settled, Small, Early, NeedsMemory, NeedsApps, NeedsCores, TooHot, MemoryShort, Behind} {
		if seen[why] < 100 {
			t.Errorf("reason %q came up %d times, so the snapshots do not exercise it", why, seen[why])
		}
	}
}

// brokenProperty names the first property that the verdicts break.
func brokenProperty(s Snapshot, verdicts []Decision) string {
	if !reflect.DeepEqual(verdicts, Decide(s)) {
		return "the same snapshot gets the same verdicts"
	}
	progress := slices.ContainsFunc(s.Jobs, func(j Job) bool { return !j.Waiting() && j.progressing(s.Now) })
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

	waiting := slices.DeleteFunc(slices.Clone(s.Jobs), func(j Job) bool { return !j.Waiting() })
	if len(verdicts) != len(waiting) {
		return "every waiting job gets one verdict"
	}
	var head *Job
	position, byRule2 := 0, false
	// Small jobs that were started because they fit are not in the lane. They count against the room.
	var lanePeak Bytes
	var laneCores float64
	for i, d := range verdicts {
		if d.PID != waiting[i].PID {
			return "verdicts are in queue order"
		}
		if !d.Start {
			position++
			if head == nil {
				head = &waiting[i]
			}
			if d.Position != position || d.Wait < 0 {
				return "positions are 1 to n in queue order"
			}
			continue
		}
		switch {
		case d.Position != 0 || d.Wait != 0:
			return "a job that starts has no position and no wait"
		case head != nil && d.Reason != Small && s.Now.Sub(head.Submitted) >= 3*time.Minute:
			return "only a small job passes a head that has waited 3 minutes"
		case s.Machine.MemoryShort && (d.Reason == Fits || d.Reason == Early):
			return "nothing fits while memory is short"
		case d.Reason == Alone && progress:
			return "alone means that no job makes progress"
		case d.Reason == Settled && !progress:
			return "settled means that a job still makes progress"
		}
		if d.Reason == Small {
			lanePeak += waiting[i].High
			laneCores += waiting[i].Estimate.Cores
		}
		if lanePeak > s.Machine.RAM/64 || laneCores > 2 {
			return "small jobs stay inside their lane"
		}
		progress = true
		byRule2 = byRule2 || d.Reason == Alone || d.Reason == Settled
	}
	if byRule2 {
		return ""
	}

	after := s
	after.Jobs = slices.Clone(s.Jobs)
	for _, d := range verdicts {
		if d.Start {
			after.Jobs[d.PID-1].Started = s.Now
		}
	}
	if Room(after) < min(Room(s), 0)-2*margin(s.Machine.RAM/64) {
		return "only the lane may take more than the room"
	}
	return ""
}
