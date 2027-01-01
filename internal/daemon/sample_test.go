package daemon

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func TestLearning(t *testing.T) {
	path := t.TempDir() + "/history.json"
	h := loadHistory(path)
	now := time.Now()
	m := sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}
	j := state.Job{Job: sched.Job{Started: now.Add(-time.Millisecond)}}
	var s samples
	run := s.result(j, now, true, m)
	if run.Peak != m.RAM/64 {
		t.Fatal(run)
	}
	argv := []string{"cargo", "build", "--token", "SECRET"}
	first := h.identify(1, "a", argv)
	h.Learn(first, run, m, now)
	again := h.identify(1, "a", argv)
	if again.Command == first.Command || h.identify(1, "b", argv).Command != first.Command {
		t.Fatal("fresh and repeated runs mixed")
	}
	if other := h.identify(1, "b", []string{"cargo", "build", "-j4"}); other.Family != first.Family || other.Command == first.Command {
		t.Fatal("wrong family")
	}
	run.Peak = 700 * sched.MiB
	h.Learn(again, run, m, now)
	run.Peak = 5 * sched.MiB
	for range 5 {
		h.Learn(again, run, m, now)
	}
	if err := replace(path, h); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "SECRET") {
		t.Fatal("saved secret")
	}
	h = loadHistory(path)
	if _, high := h.Estimate(again, m, now); high != 700*sched.MiB {
		t.Fatal(high)
	}
	if _, high := h.Estimate(first, m, now); high != m.RAM/64 {
		t.Fatal(high)
	}
	s.outside(100*sched.MiB, 100*sched.MiB)
	s.outside(900*sched.MiB, 100*sched.MiB)
	s.outside(-800*sched.MiB, 0)
	if got := s.result(j, now, false, m); got.Elsewhere != 800*sched.MiB || got.Clean {
		t.Fatal(got)
	}
}

func TestProgress(t *testing.T) {
	now := time.Now()
	j := state.Job{Job: sched.Job{Started: now, GrewAt: now, ProgressAt: now}}
	var s samples
	u := mac.Usage{Footprint: 100 * sched.MiB}
	for n := 1; n <= 20; n++ {
		u.CPU += 20 * time.Millisecond
		u.Runnable += 150 * time.Millisecond
		u.Footprint += sched.MiB
		s.observe(&j, now.Add(time.Duration(n)*time.Second), 10, []mac.Usage{u})
	}
	if j.Demand != .15 || j.Cores != .02 || !j.Slowed || j.ProgressAt != s.last || now == j.GrewAt || j.GrewAt == s.last {
		t.Fatal(j)
	}
	u.PageIns++
	s.observe(&j, now.Add(36*time.Second), 10, []mac.Usage{u})
	if j.Demand != 0 || j.ProgressAt == s.last {
		t.Fatal("one page held up the queue", j)
	}
	u.PageIns += 2048
	s.observe(&j, now.Add(37*time.Second), 10, []mac.Usage{u})
	if j.ProgressAt != s.last {
		t.Fatal("missed page-ins", j)
	}
}

func TestSwapHysteresis(t *testing.T) {
	var m machine
	at := time.Now()
	for _, step := range []struct {
		seconds, mb int
		short       bool
	}{{0, 0, false}, {5, 100, false}, {10, 260, true}, {22, 260, true}, {26, 270, false}, {70, 500, false}, {110, 1200, true}} {
		m.update(at.Add(time.Duration(step.seconds)*time.Second), mac.Reading{Pressure: mac.PressureWarning, SwapOut: sched.Bytes(step.mb) * sched.MiB})
		if m.MemoryShort != step.short {
			t.Fatal(step, m)
		}
	}
}

func TestPressureAndHeat(t *testing.T) {
	var m machine
	now := time.Now()
	for _, step := range []struct {
		pressure   uint32
		thermal    uint64
		swap       sched.Bytes
		short, hot bool
	}{
		{mac.PressureNormal, mac.ThermalNominal, 0, false, false},
		{mac.PressureNormal, mac.ThermalHeavy, sched.GiB, false, false},
		{mac.PressureWarning, mac.ThermalTrapping, sched.GiB, false, true},
		{mac.PressureWarning, mac.ThermalSleeping, 2 * sched.GiB, true, true},
		{mac.PressureNormal, mac.ThermalModerate, 3 * sched.GiB, false, false},
		{mac.PressureCritical, mac.ThermalHeavy, 3 * sched.GiB, true, false},
	} {
		m.update(now, mac.Reading{Pressure: step.pressure, SwapOut: step.swap, ThermalKnown: true, Thermal: step.thermal})
		if m.MemoryShort != step.short || m.Hot != step.hot {
			t.Fatal(step, m)
		}
		now = now.Add(time.Second)
	}
}

func TestPeakBetweenSamplesAndDiskProgress(t *testing.T) {
	var s samples
	start := time.Now()
	j := state.Job{Job: sched.Job{Started: start}}
	u := mac.Usage{Footprint: 2 * sched.MiB, Highest: 200 * sched.MiB, Disk: 20 * sched.MiB}
	s.observe(&j, start.Add(window), 10, []mac.Usage{u})
	if j.ProgressAt != s.last || j.Footprint != 2*sched.MiB || j.Highest != 200*sched.MiB {
		t.Fatal(j)
	}
	s.observe(&j, start.Add(2*window), 10, []mac.Usage{u})
	if s.last.Sub(j.ProgressAt) < window {
		t.Fatal("disk activity counted twice")
	}
}

func TestARepeatRunStartsFromWhatTheFirstOneShowed(t *testing.T) {
	h, m, now := loadHistory(""), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}, time.Now()
	argv := []string{"cargo", "test"}
	h.Learn(h.identify(1, "a", argv), sched.Run{Peak: 300 * sched.MiB, Cores: 1, Duration: time.Minute, Clean: true}, m, now)
	again := h.identify(1, "a", argv)
	if e, _ := h.Estimate(again, m, now); e.Memory != 300*sched.MiB || e.Cores != 1 {
		t.Errorf("second run in the same folder: %+v", e)
	}
}

func TestARepeatWithNothingToDoDoesNotHideTheFirstBuild(t *testing.T) {
	h, m, now := loadHistory(""), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}, time.Now()
	argv := []string{"xcodebuild"}
	h.Learn(h.identify(1, "a", argv), sched.Run{Peak: 4 * sched.GiB, Cores: 8, Duration: 2 * time.Minute, Clean: true}, m, now)
	again := h.identify(1, "a", argv)
	for range 5 {
		h.Learn(again, sched.Run{Peak: 200 * sched.MiB, Cores: 1, Duration: 4 * time.Second, Clean: true}, m, now)
	}
	e, high := h.Estimate(again, m, now)
	if e.Memory != 3*sched.GiB || e.Most != 4*sched.GiB || high != 4*sched.GiB {
		t.Errorf("expected memory %d, most %d, high %d", e.Memory, e.Most, high)
	}
	if e.Cores != 1 || e.Duration != 4*time.Second {
		t.Errorf("the repeats say how long it runs: %+v", e)
	}
	if e, _ := h.Estimate(again, m, now.Add(31*24*time.Hour)); e.Memory != 200*sched.MiB {
		t.Errorf("a month later: %+v", e)
	}
}

func TestShortLivedChildrenCount(t *testing.T) {
	now := time.Now()
	j := state.Job{Job: sched.Job{Started: now, ProgressAt: now}}
	var s samples
	shell := mac.Usage{ID: mac.ID{PID: 7}}
	for n := 1; n <= 20; n++ {
		tree := []mac.Usage{shell}
		if n <= 10 {
			tree[0].Children = time.Duration(n) * time.Second
		} else if n < 15 {
			tree[0].Children = 10 * time.Second
			tree = append(tree, mac.Usage{ID: mac.ID{PID: 8}, Parent: 7, CPU: time.Duration(n-10) * time.Second})
		} else {
			tree[0].Children = time.Duration(n) * time.Second
		}
		s.observe(&j, now.Add(time.Duration(n)*time.Second), 10, tree)
	}
	if j.Cores < .99 || j.Cores > 1.01 || j.Demand != j.Cores || s.work != 20*time.Second || j.ProgressAt != s.last {
		t.Error(j.Cores, j.Demand, s.work)
	}
}

func TestOnlyTheParentGetsTheTimeOfAChild(t *testing.T) {
	now := time.Now()
	leader, worker := mac.Usage{ID: mac.ID{PID: 7}, CPU: 3 * time.Second}, mac.Usage{ID: mac.ID{PID: 8}, Parent: 7}
	child := mac.Usage{ID: mac.ID{PID: 9}, Parent: 8, CPU: 2 * time.Second}
	collected, reparented := worker, worker
	collected.Children = 2 * time.Second
	reparented.Parent, reparented.Children = 1, 3*time.Second
	j := state.Job{Job: sched.Job{Started: now}}
	var s samples
	for n, step := range []struct {
		tree []mac.Usage
		work time.Duration
	}{
		{[]mac.Usage{leader, worker, child}, 5 * time.Second},
		{[]mac.Usage{leader, worker}, 5 * time.Second},
		{[]mac.Usage{leader, collected}, 5 * time.Second},
		{[]mac.Usage{reparented}, 6 * time.Second},
	} {
		s.observe(&j, now.Add(time.Duration(n+1)*time.Second), 10, step.tree)
		if s.work != step.work {
			t.Errorf("sample %d: %v of work, want %v", n+1, s.work, step.work)
		}
	}
}

func TestAFailedRepeatRaisesWhatTheFirstRunShowed(t *testing.T) {
	h, m, now := loadHistory(""), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}, time.Now()
	argv := []string{"make", "all"}
	h.Learn(h.identify(1, "a", argv), sched.Run{Peak: 64 * sched.MiB, Duration: time.Second, Clean: true}, m, now)
	again := h.identify(1, "a", argv)
	h.Learn(again, sched.Run{Peak: 8 * sched.GiB, Duration: 5 * time.Minute}, m, now)
	if e, high := h.Estimate(again, m, now); e.Memory != 6*sched.GiB || high != 8*sched.GiB {
		t.Errorf("after a failed run with 8 GiB: %+v and %d", e, high)
	}
}

func TestARetryKeepsItsReserve(t *testing.T) {
	now := time.Now()
	j := &job{}
	j.PID, j.Session, j.Place, j.Submitted = 42, "a", now.Add(-time.Minute), now
	j.Estimate = sched.Estimate{Memory: 3 * sched.GiB, Duration: time.Minute}
	s := server{jobs: map[int]*job{42: j}, replies: map[int]int{42: -1}}
	s.machine.Machine = sched.Machine{RAM: 16 * sched.GiB, CPUs: 10, Free: 8 * sched.GiB}
	s.schedule(now, []*job{j})
	before := s.turns.Jobs[42].Reserve
	s.schedule(now.Add(time.Second), []*job{j})
	if after := s.turns.Jobs[42].Reserve; before == 0 || after < before*.9 {
		t.Errorf("the reserve fell from %.1f to %.1f in a second", before, after)
	}
}

func TestAFullMacIsNotSlowedByOthers(t *testing.T) {
	now := time.Now()
	for cpus, want := range map[int]bool{10: false, 24: true} {
		j := state.Job{Job: sched.Job{Started: now}}
		var s samples
		s.observe(&j, now.Add(window), cpus, []mac.Usage{{CPU: 10 * window, Runnable: 24 * window}})
		if j.Slowed != want {
			t.Errorf("10 cores of %d with work for 24: slowed %v", cpus, j.Slowed)
		}
	}
}

func TestAFailedFirstRunIsTheFirstOne(t *testing.T) {
	h, m, now := loadHistory(""), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}, time.Now()
	argv := []string{"cargo", "test"}
	h.Learn(h.identify(1, "a", argv), sched.Run{Peak: 800 * sched.MiB, Duration: 3 * time.Second}, m, now)
	h.Learn(h.identify(1, "a", argv), sched.Run{Peak: 2 * sched.MiB, Duration: time.Second, Clean: true}, m, now)
	if e, _ := h.Estimate(h.identify(1, "b", argv), m, now); e.Memory < 3*sched.GiB {
		t.Error("a fresh folder expects only", e.Memory)
	}
}

func TestAStoppedServerShowsWhatItNeeds(t *testing.T) {
	now := time.Now()
	const settled = 90 * time.Second
	for _, c := range []struct {
		name        string
		argv        string
		exit        int
		sinceGrowth time.Duration
		demand      float64
		unseen      bool
		learned     bool
	}{
		{"SIGTERM", "npx next start", 143, settled, 0, false, true},
		{"Ctrl-C", "next start", 130, settled, 0, false, true},
		{"it was still growing", "npx next start", 143, 5 * time.Second, 0, false, false},
		{"it was still compiling", "npx next start", 143, settled, 4, false, false},
		{"it failed", "npx next start", 1, settled, 0, false, false},
		{"it crashed", "npx next start", 139, settled, 0, false, false},
		{"someone killed it", "npx next start", 137, settled, 0, false, false},
		{"a script that may build first", "npm start", 143, settled, 0, false, false},
		{"himem did not watch", "npx next start", 143, settled, 0, true, false},
		{"a build that waited for a lock until a time limit", "xcodebuild build", 143, settled, 0, false, false},
	} {
		h, m := loadHistory(""), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}
		argv := strings.Fields(c.argv)
		unknown, _ := h.Estimate(h.identify(1, "a", argv), m, now)
		j := &job{keys: h.identify(1, "a", argv), exit: c.exit}
		j.Started, j.GrewAt, j.ProgressAt = now.Add(-2*time.Minute), now.Add(-c.sinceGrowth), now
		j.Estimate, j.Highest, j.Demand = unknown, 130*sched.MiB, c.demand
		j.samples.elsewhere = 2 * sched.GiB
		h.Learn(j.keys, j.outcome(now, c.unseen, m), m, now)

		next, _ := h.Estimate(h.identify(1, "a", argv), m, now)
		if learned := next.Memory == 130*sched.MiB; learned != c.learned || !learned && next.Memory != unknown.Memory {
			t.Errorf("%s: the next one is expected to need %d MiB", c.name, next.Memory/sched.MiB)
		}
		if next.Duration != 0 || next.Times != unknown.Times {
			t.Errorf("%s: it says when the next one ends: %+v", c.name, next)
		}
	}
}

func TestWhatAStoppedServerDoesNotShow(t *testing.T) {
	m, now := sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}, time.Now()
	argv := []string{"npx", "next", "start"}
	served := sched.Run{Peak: 128 * sched.MiB, Duration: 90 * time.Second, Served: true}

	h := loadHistory("")
	h.Learn(h.identify(1, "a", argv), served, m, now)
	h.Learn(h.identify(1, "a", argv), sched.Run{Peak: 2 * sched.GiB, Duration: 25 * time.Second}, m, now)
	if e, high := h.Estimate(h.identify(1, "a", argv), m, now); e.Memory < 3*sched.GiB/2 || high < 2*sched.GiB {
		t.Error("a failed repeat needed 2 GiB, and the next one is expected to need", e.Memory/sched.MiB, high/sched.MiB)
	}

	h = loadHistory("")
	for _, port := range []string{"3001", "3002", "3003"} {
		h.Learn(h.identify(1, port, append(argv, "-p", port)), served, m, now)
	}
	if e, _ := h.Estimate(h.identify(1, "b", append(argv, "-p", "3004")), m, now); e.Memory != 3*sched.GiB {
		t.Error("three servers speak for a fourth", e.Memory/sched.MiB)
	}
}

func TestNothingStartsBesideAStalledJob(t *testing.T) {
	start := time.Now()
	stalled := &job{}
	stalled.PID, stalled.Session = 41, "a"
	stalled.Submitted, stalled.Place, stalled.Started = start, start, start
	stalled.GrewAt, stalled.ProgressAt = start, start
	next := &job{}
	next.PID, next.Session = 42, "b"
	next.Submitted, next.Place = start.Add(20*time.Second), start.Add(20*time.Second)
	s := server{jobs: map[int]*job{41: stalled, 42: next}, replies: map[int]int{42: -1}}
	s.machine.Machine = sched.Machine{RAM: 32 * sched.GiB, CPUs: 12}
	next.Estimate = sched.Expect(s.machine.Machine, sched.Record{}, sched.Record{}, start)

	usage := mac.Usage{Footprint: 2 * sched.GiB}
	var swapped sched.Bytes
	for at := 2 * time.Second; at <= time.Minute; at += 2 * time.Second {
		now := start.Add(at)
		usage.CPU += 100 * time.Millisecond
		usage.Runnable += 150 * time.Millisecond
		usage.PageIns += 20
		swapped += 100 * sched.MiB
		s.machine.update(now, mac.Reading{Free: 200 * sched.MiB, Pressure: mac.PressureCritical, SwapOut: swapped})
		stalled.samples.observe(&stalled.Job, now, 12, []mac.Usage{usage})
		if now.Before(next.Submitted) {
			continue
		}
		s.schedule(now, []*job{stalled, next})
		if !next.Waiting() {
			t.Fatalf("a command that may need 4 GiB started as %q with 200 MiB free, %v after one that waits for its pages", next.Decision.Reason, at)
		}
	}

	delete(s.jobs, 41)
	if s.schedule(start.Add(62*time.Second), []*job{next}); next.Waiting() {
		t.Error("nothing else runs, and it still waits")
	}
}
