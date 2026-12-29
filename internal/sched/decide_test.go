package sched

import (
	"slices"
	"testing"
	"time"
)

// A job in these tests needs 3 GiB and 2 cores unless an option says otherwise.
type option func(*Job)

func waits(pid int, waited time.Duration, opts ...option) Job {
	j := Job{PID: pid, Submitted: now.Add(-waited), Estimate: Estimate{Memory: 3 * GiB, Cores: 2}}
	for _, o := range opts {
		o(&j)
	}
	return j
}

// runs is a job that is busy now and has grown to the end.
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
func usually(d time.Duration) option   { return func(j *Job) { j.Estimate.Duration = d } }
func holds(b Bytes) option             { return func(j *Job) { j.Footprint = b } }
func demands(n float64) option         { return func(j *Job) { j.Demand = n } }
func grew(ago time.Duration) option    { return func(j *Job) { j.GrewAt = now.Add(-ago) } }
func stopped(ago time.Duration) option { return func(j *Job) { j.ProgressAt = now.Add(-ago) } }

// small is a job that himem knows to need 100 MiB and one core.
func small(j *Job) {
	j.High, j.Footprint = 100*MiB, 0
	j.Estimate = Estimate{Memory: 110 * MiB, Cores: 1, Duration: 2 * time.Second}
	if !j.Waiting() {
		j.Footprint, j.Demand = 100*MiB, 1
	}
}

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
		want []Decision // Start and Reason only
	}{
		// Rule 1.
		{"starts while it fits", air, jobs{waits(1, 0), waits(2, 0, needs(GiB))},
			verdicts(started(Fits), started(Fits))},
		{"memory that a running job has yet to use is taken", air, jobs{runs(1, 5*time.Second, holds(0)), waits(2, 0)},
			verdicts(queued(NeedsMemory))},
		{"an estimated core is taken for 15 s", air, jobs{runs(1, 14*time.Second, needs(0), cores(14), demands(1)), waits(2, 0)},
			verdicts(queued(NeedsCores))},
		{"then the measured one counts", air, jobs{runs(1, 15*time.Second, needs(0), cores(14), demands(1)), waits(2, 0)},
			verdicts(started(Fits))},
		{"heat lowers the core limit", hot(air), jobs{runs(1, time.Minute, needs(0), demands(9)), waits(2, 0)},
			verdicts(queued(TooHot))},
		{"heat is not the reason when a cool Mac would not do", hot(air), jobs{runs(1, time.Minute, needs(0), demands(14)), waits(2, 0)},
			verdicts(queued(NeedsCores))},
		{"nothing fits while memory is short", short(air), jobs{runs(1, time.Minute, needs(0)), waits(2, 0, needs(MiB))},
			verdicts(queued(MemoryShort))},
		{"apps are the reason when the jobs hold too little", withFree(air, 2*GiB), jobs{runs(1, time.Minute, needs(GiB)), waits(2, 0)},
			verdicts(queued(NeedsApps))},
		{"jobs are the reason when they hold enough", withFree(air, 2*GiB), jobs{runs(1, time.Minute, holds(2*GiB)), waits(2, 0)},
			verdicts(queued(NeedsMemory))},

		// Rule 2.
		{"alone starts whatever its size and the pressure", short(withFree(air, 0)), jobs{waits(1, 0, needs(30*GiB)), waits(2, 0, needs(MiB))},
			verdicts(started(Alone), queued(MemoryShort))},
		{"a job without progress for 15 s has no claim and blocks nobody", air, jobs{runs(1, time.Minute, holds(0), stopped(15*time.Second)), waits(2, 0, needs(9*GiB))},
			verdicts(started(Alone))},
		{"attack-fable 2: a first build that runs for an hour still blocks", short(air), jobs{runs(1, time.Hour, holds(6*GiB)), waits(2, 9*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"astra: so does one that has settled", short(air), jobs{runs(1, 11*time.Minute, grew(5*time.Minute)), waits(2, 9*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"until the head has waited 10 minutes", short(air), jobs{runs(1, 11*time.Minute, grew(5*time.Minute)), waits(2, 10*time.Minute)},
			verdicts(started(Settled))},
		{"but a job that still grows blocks for longer", short(air), jobs{runs(1, time.Hour), waits(2, 20*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"and so does one within twice its usual time", short(air), jobs{runs(1, 19*time.Minute, usually(10*time.Minute), grew(5*time.Minute)), waits(2, 11*time.Minute)},
			verdicts(queued(MemoryShort))},
		{"astra: a light watcher blocks nobody once its claim is gone", short(air), jobs{runs(1, 2*time.Minute, grew(2*time.Minute), demands(0.3)), waits(2, 0)},
			verdicts(started(Settled))},

		// Rule 3.
		{"small starts past a blocked head", short(air), jobs{runs(1, time.Minute), waits(2, time.Hour), waits(3, 0, small)},
			verdicts(queued(MemoryShort), started(Small))},
		{"the small lane holds RAM/64", short(air), jobs{runs(1, time.Minute), waits(2, 0, small), waits(3, 0, small), waits(4, 0, small)},
			verdicts(started(Small), started(Small), queued(MemoryShort))},
		{"astra: and two cores, also when hot", short(hot(air)), jobs{runs(1, time.Minute, demands(9)), runs(2, time.Second, small), runs(3, time.Second, small, func(j *Job) { j.High = MiB }), waits(4, 0, small, func(j *Job) { j.High = MiB })},
			verdicts(queued(MemoryShort))},
		{"astra: a small job that needs many cores is not small", hot(air), jobs{runs(1, time.Minute, demands(9)), waits(2, 0, small, cores(5))},
			verdicts(queued(TooHot))},
		{"without a clean run nothing is known to be small", short(air), jobs{runs(1, time.Minute), waits(2, 0, small, func(j *Job) { j.High = 0 })},
			verdicts(queued(MemoryShort))},
		{"astra: small jobs do not take the head's memory", withFree(air, 4*GiB-200*MiB), jobs{runs(1, time.Minute, needs(0)), runs(2, time.Second, small), runs(3, time.Second, small), waits(4, 0)},
			verdicts(started(Fits))},
		{"astra: nor do they block it when memory is short", short(air), jobs{runs(1, time.Second, small), waits(2, 0)},
			verdicts(started(Settled))},

		// Rule 4.
		{"a job that ends before the head can start passes", air, jobs{runs(1, time.Minute, usually(3*time.Minute)), waits(2, 90*time.Second, needs(4*GiB)), waits(3, 0, needs(GiB), usually(96*time.Second))},
			verdicts(queued(NeedsMemory), started(Early))},
		{"a longer one does not", air, jobs{runs(1, time.Minute, usually(3*time.Minute)), waits(2, 90*time.Second, needs(4*GiB)), waits(3, 0, needs(GiB), usually(97*time.Second))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"nor does one that has never run", air, jobs{runs(1, time.Minute, usually(3*time.Minute)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"a job under 10 s passes a head with no predicted start", air, jobs{runs(1, time.Minute), waits(2, 179*time.Second, needs(4*GiB)), waits(3, 0, needs(GiB), usually(9*time.Second))},
			verdicts(queued(NeedsMemory), started(Early))},
		{"any job passes such a head for 60 s", air, jobs{runs(1, time.Minute), waits(2, 59*time.Second, needs(4*GiB)), waits(3, 0, needs(GiB))},
			verdicts(queued(NeedsMemory), started(Early))},
		{"and then no longer", air, jobs{runs(1, time.Minute), waits(2, time.Minute, needs(4*GiB)), waits(3, 0, needs(GiB))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"nothing passes a head that has waited 3 minutes", air, jobs{runs(1, time.Minute), waits(2, 3*time.Minute, needs(4*GiB)), waits(3, 0, needs(GiB), usually(time.Second))},
			verdicts(queued(NeedsMemory), queued(Behind))},
		{"a job behind the head that does not fit names its own reason", air, jobs{runs(1, time.Minute, demands(14)), waits(2, 0, needs(4*GiB)), waits(3, 0, needs(GiB))},
			verdicts(queued(NeedsMemory), queued(NeedsCores))},

		// Claims.
		{"attack-fable 5: an unknown command that stays small gives its claim back after 2 minutes", air, jobs{runs(1, 2*time.Minute, grew(2*time.Minute), holds(200*MiB)), waits(2, 0)},
			verdicts(started(Fits))},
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
		{"60 s after it last grew", room(grew(time.Minute)), -2 * GiB},
		{"half way", room(grew(90 * time.Second)), -GiB},
		{"60 s later", room(grew(2 * time.Minute)), 0},
		{"within twice its usual time", room(grew(time.Hour), usually(31*time.Minute)), -2 * GiB},
		{"just past twice its usual time", room(grew(time.Hour), usually(29*time.Minute+45*time.Second)), -GiB},
		{"above its estimate", room(holds(4 * GiB)), 0},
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
		{"until enough memory is free", air, []Job{runs(1, m, usually(2*m)), runs(2, m, usually(4*m)), waits(3, m, needs(2*GiB))},
			[]time.Duration{m}},
		{"until the last job ends when nothing smaller helps", air, []Job{runs(1, m, usually(2*m)), runs(2, m, usually(4*m)), waits(3, m, needs(30*GiB))},
			[]time.Duration{3 * m}},
		{"until the last job ends while memory is short", short(air), []Job{runs(1, m, usually(2*m)), runs(2, m, usually(4*m)), waits(3, m, needs(MiB))},
			[]time.Duration{3 * m}},
		{"the next job also waits for the head", air, []Job{runs(1, m, usually(2*m)), waits(2, m, needs(4*GiB), usually(5*m)), waits(3, m, needs(4*GiB))},
			[]time.Duration{m, 6 * m}},
		{"unknown behind a head that has never run", air, []Job{runs(1, m, usually(2*m)), waits(2, m, needs(4*GiB)), waits(3, m, needs(4*GiB))},
			[]time.Duration{m, 0}},
		{"unknown when it depends on a job that has never run", air, []Job{runs(1, m), waits(2, m, needs(4*GiB))},
			[]time.Duration{0}},
		{"known when the job that has never run does not matter", withFree(air, 5*GiB), []Job{runs(1, m, needs(0)), runs(2, m, usually(3*m)), waits(3, m, needs(4*GiB))},
			[]time.Duration{2 * m}},
		{"unknown when the job is past its usual time", air, []Job{runs(1, 2*m, usually(2*m)), waits(2, m, needs(4*GiB))},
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
