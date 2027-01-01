package sched

import (
	"slices"
	"strconv"
	"testing"
	"time"
)

type option func(*Job)

func waits(pid int, waited time.Duration, opts ...option) Job {
	j := Job{PID: pid, Submitted: now.Add(-waited), Estimate: Estimate{Memory: 3 * GiB, Cores: 2}}
	for _, o := range opts {
		o(&j)
	}
	return j
}

func runs(pid int, age time.Duration, opts ...option) Job {
	j := Job{PID: pid, Submitted: now.Add(-age), Started: now.Add(-age), GrewAt: now, ProgressAt: now,
		Demand: 2, Footprint: GiB, Estimate: Estimate{Memory: 3 * GiB, Cores: 2}}
	for _, o := range opts {
		o(&j)
	}
	return j
}

func needs(b Bytes) option             { return func(j *Job) { j.Estimate.Memory = b } }
func cores(n float64) option           { return func(j *Job) { j.Estimate.Cores = n } }
func most(b Bytes) option              { return func(j *Job) { j.Estimate.Most = b } }
func highest(b Bytes) option           { return func(j *Job) { j.Highest = b } }
func delegates(j *Job)                 { j.Delegates = true }
func holds(b Bytes) option             { return func(j *Job) { j.Footprint = b } }
func demands(n float64) option         { return func(j *Job) { j.Demand = n } }
func grew(ago time.Duration) option    { return func(j *Job) { j.GrewAt = now.Add(-ago) } }
func stopped(ago time.Duration) option { return func(j *Job) { j.ProgressAt = now.Add(-ago) } }

func usually(times ...time.Duration) option {
	return func(j *Job) {
		j.Estimate.Duration = times[len(times)/2]
		copy(j.Estimate.Times[:], times)
	}
}

func often(d time.Duration) option { return usually(d, d, d, d, d) }

func small(j *Job) {
	j.Footprint = 0
	j.Estimate = Estimate{Memory: 110 * MiB, Most: 110 * MiB, Cores: 1, Duration: 2 * time.Second}
	if !j.Waiting() {
		j.Footprint, j.Demand = 100*MiB, 1
	}
}

func tiny(j *Job) { j.Estimate.Memory, j.Estimate.Most = MiB, MiB }

func knownByFamily(j *Job) { j.Estimate.Duration = 0 }

func hot(m Machine) Machine                  { m.Hot = true; return m }
func short(m Machine) Machine                { m.MemoryShort = true; return m }
func withFree(m Machine, free Bytes) Machine { m.Free = free; return m }

func TestRules(t *testing.T) {
	type jobs []Job
	started := func(r Reason) Decision { return Decision{Start: true, Reason: r} }
	queued := func(r Reason) Decision { return Decision{Reason: r} }
	verdicts := func(d ...Decision) []Decision { return d }

	for _, c := range []struct {
		name string
		m    Machine
		jobs jobs
		want []Decision
	}{
		{"starts while it fits", air, jobs{waits(1, 0), waits(2, 0, needs(GiB))},
			verdicts(started(Fits), started(Fits))},
		{"memory that a running job has yet to use is taken", air, jobs{runs(1, 5*time.Second, holds(0)), waits(2, 0)},
			verdicts(queued(NeedsMemory))},
		{"an estimated core is taken for 15 s", air, jobs{runs(1, 14*time.Second, needs(0), cores(14), demands(1)), waits(2, 0)},
			verdicts(queued(NeedsCores))},
		{"then the measured one counts", air, jobs{runs(1, 15*time.Second, needs(0), cores(14), demands(1)), waits(2, 0)},
			verdicts(started(Fits))},
		{"nothing fits while the Mac is hot", hot(air), jobs{runs(1, time.Minute, needs(0)), waits(2, 0, needs(MiB))},
			verdicts(queued(TooHot))},
		{"but a job alone starts", hot(air), jobs{waits(1, 0), waits(2, 0)},
			verdicts(started(Alone), queued(TooHot))},
		{"and so does a small one", hot(air), jobs{runs(1, time.Minute), waits(2, 0, small)},
			verdicts(started(Small))},
		{"docker keeps its estimated cores", air, jobs{runs(1, time.Hour, needs(0), cores(14), demands(0), delegates), waits(2, 0)},
			verdicts(queued(NeedsCores))},
		{"nothing fits while memory is short", short(air), jobs{runs(1, time.Minute, needs(0)), waits(2, 0, needs(MiB))},
			verdicts(queued(MemoryShort))},
		{"apps are the reason when the jobs hold too little", withFree(air, 2*GiB), jobs{runs(1, time.Minute, needs(GiB)), waits(2, 0)},
			verdicts(queued(NeedsApps))},
		{"jobs are the reason when they hold enough", withFree(air, 2*GiB), jobs{runs(1, time.Minute, holds(2*GiB)), waits(2, 0)},
			verdicts(queued(NeedsMemory))},

		{"alone starts whatever its size and the pressure", short(withFree(air, 0)), jobs{waits(1, 0, needs(30*GiB)), waits(2, 0, needs(MiB))},
			verdicts(started(Alone), queued(MemoryShort))},
		{"a job without progress for 15 s has no claim and blocks nobody", air, jobs{runs(1, time.Minute, holds(0), stopped(15*time.Second)), waits(2, 0, needs(9*GiB))},
			verdicts(started(Alone))},
		{"attack-fable 2: a first build that runs for an hour still blocks", short(air), jobs{runs(1, time.Hour, holds(6*GiB)), waits(2, 9*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"astra: so does one that has settled", short(air), jobs{runs(1, 11*time.Minute, grew(7*time.Minute)), waits(2, 10*time.Minute-1)},
			verdicts(queued(MemoryShort))},
		{"until the head has waited 10 minutes", short(air), jobs{runs(1, 11*time.Minute, grew(5*time.Minute)), waits(2, 10*time.Minute)},
			verdicts(started(Settled))},
		{"but a job that still grows blocks for longer", short(air), jobs{runs(1, time.Hour), waits(2, 20*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"and so does one within twice its usual time", short(air), jobs{runs(1, 19*time.Minute, often(10*time.Minute), grew(5*time.Minute)), waits(2, 11*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"docker blocks although its own processes do nothing", short(air), jobs{runs(1, time.Hour, stopped(time.Hour), delegates), waits(2, 0)},
			verdicts(queued(MemoryShort))},
		{"astra: a light watcher blocks nobody once its claim is gone", short(air), jobs{runs(1, 5*time.Minute, grew(2*time.Minute), demands(0.3)), waits(2, 0)},
			verdicts(started(Settled))},

		{"a job that stops early on a Mac short of memory may be waiting for its pages", short(withFree(air, 0)), jobs{runs(1, 50*time.Second, stopped(40*time.Second)), waits(2, 25*time.Second)},
			verdicts(queued(MemoryShort))},
		{"also while macOS reports no shortage but less than the floor is free", withFree(air, GiB-1), jobs{runs(1, 50*time.Second, stopped(40*time.Second)), waits(2, 25*time.Second)},
			verdicts(queued(NeedsApps))},
		{"so may one that looks like a light watcher", short(air), jobs{runs(1, 4*time.Minute, grew(3*time.Minute), demands(0.3)), waits(2, 0)},
			verdicts(queued(MemoryShort))},
		{"its flat peak proves nothing then, even to a head that has waited long", short(air), jobs{runs(1, 2*time.Minute, grew(70*time.Second), stopped(70*time.Second)), waits(2, 11*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"and it keeps the small lane closed if it outgrew that", short(air), jobs{runs(1, 2*time.Minute, small, knownByFamily, holds(3*GiB), grew(70*time.Second), stopped(70*time.Second)), waits(2, 0), waits(3, 0, small, knownByFamily)},
			verdicts(queued(MemoryShort), queued(MemoryShort))},
		{"but not after 5 minutes", short(air), jobs{runs(1, 5*time.Minute, stopped(4*time.Minute)), waits(2, 0)},
			verdicts(started(Alone))},
		{"nor when it holds too little to matter", short(air), jobs{runs(1, 50*time.Second, holds(256*MiB), stopped(40*time.Second)), waits(2, 0)},
			verdicts(started(Alone))},
		{"nor with memory to spare", withFree(air, GiB), jobs{runs(1, 50*time.Second, stopped(40*time.Second)), waits(2, 0)},
			verdicts(started(Alone))},

		{"small starts past a blocked head", short(air), jobs{runs(1, time.Minute), waits(2, time.Hour), waits(3, 0, small)},
			verdicts(queued(MemoryShort), started(Small))},
		{"the small lane holds RAM/64", short(air), jobs{runs(1, time.Minute), waits(2, 0, small), waits(3, 0, small), waits(4, 0, small)},
			verdicts(started(Small), started(Small), queued(MemoryShort))},
		{"an idle server keeps its place in it", withFree(air, 3*GiB), jobs{runs(1, time.Minute), runs(2, time.Hour, small, stopped(time.Minute)), runs(3, time.Hour, small, stopped(time.Minute)), waits(4, 0), waits(5, 0, small)},
			verdicts(queued(NeedsMemory), queued(NeedsMemory))},
		{"astra: and two cores, also when hot", short(hot(air)), jobs{runs(1, time.Minute, demands(9)), runs(2, time.Second, small), runs(3, time.Second, small, tiny, holds(MiB)), waits(4, 0, small, tiny)},
			verdicts(queued(MemoryShort))},
		{"astra: a small job that needs many cores is not small", short(air), jobs{runs(1, time.Minute), waits(2, 0, small, cores(5))},
			verdicts(queued(MemoryShort))},
		{"clean runs of its family show that a new command is small", short(air), jobs{runs(1, time.Minute), waits(2, 0, small, knownByFamily)},
			verdicts(started(Small))},
		{"without them nothing is known to be small", short(air), jobs{runs(1, time.Minute), waits(2, 0, small, knownByFamily, needs(3*GiB), most(3*GiB))},
			verdicts(queued(MemoryShort))},
		{"a small job that outgrew the lane closes it", short(air), jobs{runs(1, time.Minute), runs(2, time.Minute, small, holds(GiB)), waits(3, 0, small)},
			verdicts(queued(MemoryShort))},
		{"until it settles", short(air), jobs{runs(1, time.Minute), runs(2, time.Hour, small, holds(GiB), grew(5*time.Minute)), waits(3, 0, small)},
			verdicts(started(Small))},
		{"astra: small jobs do not take the head's memory", withFree(air, 4*GiB-200*MiB), jobs{runs(1, time.Minute, needs(0)), runs(2, time.Second, small), runs(3, time.Second, small), waits(4, 0)},
			verdicts(started(Fits))},
		{"astra: nor do they block it when memory is short", short(air), jobs{runs(1, time.Second, small), waits(2, 0)},
			verdicts(started(Settled))},

		{"a job that ends before the head can start passes", air, jobs{runs(1, time.Minute, often(3*time.Minute)), waits(2, time.Hour, needs(4*GiB)), waits(3, 0, needs(GiB), usually(time.Second, 96*time.Second))},
			verdicts(queued(NeedsMemory), started(Early))},
		{"judged by its longest run with a quarter on top", air, jobs{runs(1, time.Minute, often(3*time.Minute)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB), usually(97*time.Second, time.Second, time.Second))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"one run is not enough to tell", air, jobs{runs(1, time.Minute, often(3*time.Minute)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB), usually(time.Minute))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"an unknown command never passes", air, jobs{runs(1, time.Minute, often(3*time.Minute)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"a job must fit with all of its 30-day peak to pass", air, jobs{runs(1, time.Minute, often(3*time.Minute)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB), most(3*GiB), often(time.Minute))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"jobs under 10 s pass until 30 s are used up", air, jobs{runs(1, time.Minute), waits(2, time.Hour, needs(4*GiB)), waits(3, 0, needs(100*MiB), often(9*time.Second)), waits(4, 0, needs(100*MiB), often(9*time.Second)), waits(5, 0, needs(100*MiB), often(9*time.Second)), waits(6, 0, needs(100*MiB), often(9*time.Second)), waits(7, 0, needs(100*MiB), often(3*time.Second))},
			verdicts(queued(NeedsMemory), started(Early), started(Early), started(Early), queued(Behind), started(Early))},
		{"or a quarter of the head's usual run", air, jobs{runs(1, time.Minute), waits(2, 0, needs(4*GiB), often(144*time.Second)), waits(3, 0, needs(100*MiB), often(9*time.Second)), waits(4, 0, needs(100*MiB), often(9*time.Second)), waits(5, 0, needs(100*MiB), often(9*time.Second)), waits(6, 0, needs(100*MiB), often(9*time.Second)), waits(7, 0, needs(100*MiB), often(9*time.Second))},
			verdicts(queued(NeedsMemory), started(Early), started(Early), started(Early), started(Early), queued(Behind))},
		{"a job behind the head that does not fit names its own reason", air, jobs{runs(1, time.Minute, demands(14)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB))},
			verdicts(queued(NeedsMemory), queued(NeedsCores))},

		{"attack-fable 5: a light unknown command gives its claim back after 2 minutes", air, jobs{runs(1, 2*time.Minute, grew(2*time.Minute), holds(200*MiB), demands(0.5)), waits(2, 0)},
			verdicts(started(Fits))},
		{"a busy one keeps it, because a link step may come", air, jobs{runs(1, 5*time.Minute, grew(5*time.Minute), holds(200*MiB)), waits(2, 0)},
			verdicts(queued(NeedsMemory))},
		{"attack-fable 5: two servers that use little do not fill the processor", withFree(air, 12*GiB), jobs{runs(1, 15*time.Second, cores(7.5), demands(0.15)), runs(2, 15*time.Second, cores(7.5), demands(0.15)), waits(3, 0)},
			verdicts(started(Fits))},
		{"attack-fable 1: a job that himem did not admit reserves nothing", air, jobs{runs(1, time.Second, needs(0), cores(0), holds(0)), waits(2, 0)},
			verdicts(started(Fits))},
	} {
		got := Decide(Snapshot{Now: now, Machine: c.m, Jobs: c.jobs})
		for i := range got {
			got[i] = Decision{Start: got[i].Start, Reason: got[i].Reason}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
}

func TestClaimFades(t *testing.T) {
	const free = 9 * GiB
	room := func(opts ...option) Bytes {
		j := runs(1, time.Hour, append([]option{holds(GiB), needs(3 * GiB)}, opts...)...)
		return Room(Snapshot{Now: now, Machine: withFree(air, free), Jobs: []Job{j}}) - (free - GiB)
	}
	for _, c := range []struct {
		name string
		got  Bytes
		want Bytes
	}{
		{"while it grows", room(), -2 * GiB},
		{"busy, 5 min after it last grew", room(grew(5 * time.Minute)), -2 * GiB},
		{"half way", room(grew(5*time.Minute + 30*time.Second)), -GiB},
		{"60 s later", room(grew(6 * time.Minute)), 0},
		{"light, 60 s after it last grew", room(demands(0.9), grew(time.Minute)), -2 * GiB},
		{"half way", room(demands(0.9), grew(90*time.Second)), -GiB},
		{"60 s later", room(demands(0.9), grew(2*time.Minute)), 0},
		{"within twice its usual time", room(grew(time.Hour), often(31*time.Minute)), -2 * GiB},
		{"just past twice its usual time", room(grew(time.Hour), often(29*time.Minute+45*time.Second)), -GiB},
		{"above its estimate, a fifth more", room(holds(5 * GiB)), -GiB},
		{"or all of its 30-day peak", room(holds(5*GiB), most(9*GiB)), -4 * GiB},
		{"measured from its highest footprint", room(highest(5 * GiB)), -5 * GiB},
		{"at its estimate", room(holds(3 * GiB)), 0},
		{"never admitted by himem", room(needs(0), holds(5*GiB)), 0},
	} {
		if c.got != c.want {
			t.Errorf("%s: %d MiB, want %d MiB", c.name, c.got/MiB, c.want/MiB)
		}
	}
}

func TestFloorGrowsWithTheMac(t *testing.T) {
	for _, c := range []struct{ ram, want Bytes }{{8 * GiB, GiB}, {16 * GiB, GiB}, {48 * GiB, 3 * GiB}} {
		if got := 6*GiB - Room(Snapshot{Now: now, Machine: Machine{CPUs: 10, RAM: c.ram, Free: 6 * GiB}}); got != c.want {
			t.Errorf("%d GiB: %d MiB, want %d MiB", c.ram/GiB, got/MiB, c.want/MiB)
		}
	}
}

func TestWait(t *testing.T) {
	const m = time.Minute
	for _, c := range []struct {
		name string
		m    Machine
		jobs []Job
		want []time.Duration
	}{
		{"until enough memory is free", air, []Job{runs(1, m, often(2*m)), runs(2, m, often(4*m)), waits(3, m, needs(2*GiB))},
			[]time.Duration{m}},
		{"until the last job ends when nothing smaller helps", air, []Job{runs(1, m, often(2*m)), runs(2, m, often(4*m)), waits(3, m, needs(30*GiB))},
			[]time.Duration{3 * m}},
		{"until the last job ends while memory is short", short(air), []Job{runs(1, m, often(2*m)), runs(2, m, often(4*m)), waits(3, m, needs(MiB))},
			[]time.Duration{3 * m}},
		{"the next job also waits for the head", air, []Job{runs(1, m, often(2*m)), waits(2, m, needs(4*GiB), often(5*m)), waits(3, m, needs(4*GiB))},
			[]time.Duration{m, 6 * m}},
		{"unknown behind a head that has never run", air, []Job{runs(1, m, often(2*m)), waits(2, m, needs(4*GiB)), waits(3, m, needs(4*GiB))},
			[]time.Duration{m, 0}},
		{"unknown when it depends on a job that has never run", air, []Job{runs(1, m), waits(2, m, needs(4*GiB))},
			[]time.Duration{0}},
		{"known when the job that has never run does not matter", withFree(air, 5*GiB), []Job{runs(1, m, needs(0)), runs(2, m, often(3*m)), waits(3, m, needs(4*GiB))},
			[]time.Duration{2 * m}},
		{"the mean of the longer past runs", air, []Job{runs(1, 2*m, usually(m, m, 3*m, 5*m)), waits(2, m, needs(4*GiB))},
			[]time.Duration{2 * m}},
		{"unknown when the job has outlived them all", air, []Job{runs(1, 2*m, often(2*m)), waits(2, m, needs(4*GiB))},
			[]time.Duration{0}},
	} {
		var got []time.Duration
		for _, d := range Decide(Snapshot{Now: now, Machine: c.m, Jobs: c.jobs}) {
			if d.Start {
				t.Errorf("%s: %d started", c.name, d.PID)
			}
			got = append(got, d.Wait)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTheBudgetIsSpentOnce(t *testing.T) {
	jobs := []Job{runs(1, time.Minute), waits(2, time.Minute, needs(4*GiB))}
	s := Snapshot{Now: now, Machine: air, Jobs: jobs}
	passed := 0
	for pid := 3; pid < 20; pid++ {
		s.Jobs = append(slices.Clone(jobs), waits(pid, 0, needs(100*MiB), often(9*time.Second)))
		s.Turns.Observe(s)
		if d := Decide(s)[1]; d.Start {
			passed++
			s.Turns.Start(s.Machine, s.Jobs[2], d)
		}
	}
	if passed != 3 {
		t.Errorf("%d jobs of 9 s passed one head on a budget of 30 s", passed)
	}
}

func TestAnEmptyQueueAllocatesNothing(t *testing.T) {
	s := Snapshot{Now: now, Machine: air, Jobs: []Job{runs(1, time.Minute), runs(2, time.Minute)}}
	s.Turns.Observe(s)
	if n := testing.AllocsPerRun(100, func() { s.Turns.Observe(s); Decide(s) }); n > 0 {
		t.Errorf("%v allocations", n)
	}
}

func BenchmarkDecide(b *testing.B) {
	for _, waiting := range []int{0, 90} {
		s := Snapshot{Now: now, Machine: air}
		for pid := range 10 {
			s.Jobs = append(s.Jobs, runs(pid+1, time.Minute, often(5*time.Minute)))
		}
		for pid := range waiting {
			j := waits(pid+11, time.Minute, often(time.Minute))
			j.Session = string(rune('a' + pid%5))
			s.Jobs = append(s.Jobs, j)
		}
		b.Run(strconv.Itoa(waiting)+" waiting", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s.Turns.Observe(s)
				Decide(s)
			}
		})
	}
}

func TestAJobThatOutgrewTheSmallLaneLeavesIt(t *testing.T) {
	spike := runs(1, time.Minute, small, needs(100*MiB), most(100*MiB), highest(5*GiB))
	s := Snapshot{Now: now, Machine: withFree(air, 7*GiB), Jobs: []Job{spike, runs(2, time.Minute, needs(GiB)), waits(3, 0, needs(4*GiB))}}
	if d := Decide(s)[0]; d.Start {
		t.Errorf("4 GiB start as %q in the room that another job reserves", d.Reason)
	}
}

func TestANewCommandOfASmallFamilyIsSmallUntilOneRunIsLarge(t *testing.T) {
	for name, largeIsFirst := range map[string]bool{"first run": true, "repeat after a rebase": false} {
		h := NewHistory()
		learn := func(first bool, command string, peak Bytes) {
			h.Learn(KeysOf(first, command, "lint"), Run{Peak: peak, Cores: 0.5, Duration: time.Second, Clean: true}, air, now)
		}
		reason := func(first bool) Reason {
			j := waits(2, 0)
			j.Estimate = h.Estimate(KeysOf(first, "lint new", "lint"), air, now)
			return Decide(Snapshot{Now: now, Machine: short(air), Jobs: []Job{runs(1, time.Minute), j}})[0].Reason
		}
		for i, want := range []Reason{MemoryShort, MemoryShort, MemoryShort, Small} {
			if got := reason(true); got != want {
				t.Errorf("%s: after %d small runs of the family: %q, want %q", name, i, got, want)
			}
			learn(true, "lint "+strconv.Itoa(i), 80*MiB)
		}
		learn(largeIsFirst, "lint 0", 2*GiB)
		for _, first := range []bool{true, false} {
			if got := reason(first); got != MemoryShort {
				t.Errorf("%s: after a large run of the family: %q, want %q", name, got, MemoryShort)
			}
		}
	}
}

func TestASmallJobClosesTheLaneOnlyWhenItOutgrowsIt(t *testing.T) {
	for held, want := range map[Bytes]Reason{217 * MiB: Small, 256 * MiB: Small, 257 * MiB: NeedsMemory} {
		linter := runs(1, 30*time.Second, holds(held), highest(held), demands(0.9), often(40*time.Second), needs(215*MiB), most(215*MiB))
		s := Snapshot{Now: now, Machine: withFree(air, 2*GiB), Jobs: []Job{linter, runs(2, time.Minute, holds(2*GiB)), waits(3, time.Minute), waits(4, 0, small, tiny)}}
		if got := Decide(s)[1].Reason; got != want {
			t.Errorf("beside a linter that holds %d MiB: %q, want %q", held/MiB, got, want)
		}
	}
}

func TestNothingPassesAHeadWhosePatienceEndsSooner(t *testing.T) {
	blocker := runs(1, 11*time.Minute, grew(7*time.Minute), usually(time.Minute, time.Minute, 20*time.Minute))
	head := waits(2, 10*time.Minute-time.Second, needs(6*GiB))
	s := Snapshot{Now: now, Machine: air, Jobs: []Job{blocker, head, waits(3, 0, needs(GiB), often(time.Minute))}}
	d := Decide(s)
	if d[0].Wait != time.Second || d[1].Start {
		t.Errorf("%+v", d)
	}
}

func TestAJobWithoutAnEstimateCountsWhatItUses(t *testing.T) {
	unscheduled := runs(1, 5*time.Second, demands(14))
	unscheduled.Estimate = Estimate{}
	s := Snapshot{Now: now, Machine: air, Jobs: []Job{unscheduled, waits(2, 0, cores(2))}}
	if d := Decide(s)[0]; d.Reason != NeedsCores {
		t.Errorf("%+v", d)
	}
}

func TestACommandLargerThanTheMacDoesNotBlameApps(t *testing.T) {
	m := Machine{RAM: 8 * GiB, CPUs: 8, Free: 7 * GiB}
	s := Snapshot{Now: now, Machine: m, Jobs: []Job{runs(1, time.Minute, needs(GiB), holds(GiB)), waits(2, 0, needs(7680*MiB))}}
	if d := Decide(s)[0]; d.Reason != NeedsMac {
		t.Errorf("%+v", d)
	}
}
