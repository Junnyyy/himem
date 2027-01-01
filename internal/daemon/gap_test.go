package daemon

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

type buildAndNext struct {
	*server
	t           *testing.T
	build, next *job
	stop        func()
}

func besideABuild(t *testing.T, start time.Time, sinceGrowth time.Duration, cores float64) buildAndNext {
	t.Helper()
	done := t.TempDir() + "/done"
	process := exec.Command("/bin/sh", "-c", `
		sleep 1000 &
		for i in 1 2 3; do
			while ! [ -e "$0" ]; do :; done &
			workers="$workers $!"
		done
		wait $workers
		wait`, done)
	process.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	must(t, process.Start())
	t.Cleanup(func() {
		unix.Kill(-process.Process.Pid, unix.SIGKILL)
		process.Wait()
	})
	usage, err := mac.ReadUsage(process.Process.Pid)
	must(t, err)

	p := buildAndNext{t: t, build: &job{}, next: &job{}}
	b, n := p.build, p.next
	p.stop = func() {
		must(t, os.WriteFile(done, nil, 0600))
		eventually(t, "an idle build", func() bool { return len(p.tree()) == 2 })
	}
	b.PID, b.ProcessStart, b.Session, b.Command = usage.PID, usage.Start, "a", "make all"
	b.Started, b.GrewAt, b.ProgressAt = start.Add(-10*time.Minute), start.Add(-sinceGrowth), start
	b.Submitted, b.Place = b.Started, b.Started
	b.Estimate = sched.Estimate{Memory: 6 * sched.GiB, Cores: 1, Duration: time.Minute}
	b.Highest, b.samples.growthBase = sched.GiB, sched.GiB
	b.Demand, b.samples.last = cores, start
	n.PID, n.Session, n.Submitted, n.Place = 1<<30, "b", start, start
	n.Estimate = sched.Estimate{Memory: 3 * sched.GiB, Cores: 1}
	p.server = &server{
		jobs: map[int]*job{b.PID: b, n.PID: n}, replies: map[int]int{n.PID: -1},
		root: t.TempDir(), log: make(chan state.Run, 2), history: loadHistory(""),
	}
	p.machine.Machine = sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}

	p.at(start)
	p.advanceAfterWork(start.Add(often/10), cores)
	return p
}

func (p buildAndNext) tree() []mac.Usage {
	p.t.Helper()
	trees, err := new(mac.Trees).Snapshot([]mac.ID{p.build.id()})
	must(p.t, err)
	return trees[p.build.id()]
}

func (p buildAndNext) advanceAfterWork(now time.Time, cores float64) {
	p.t.Helper()
	span := now.Sub(p.build.samples.last)
	cpu := func() (sum time.Duration) {
		for _, u := range p.tree() {
			sum += u.CPU
		}
		return sum
	}
	before := cpu()
	eventually(p.t, "enough work", func() bool { return (cpu() - before).Seconds() > cores*span.Seconds() })
	p.server.next = now
	p.at(now)
	if !p.build.ProgressAt.Equal(now) || p.build.Demand < cores || !p.next.Waiting() {
		p.t.Fatalf("before the gap: %+v, next %+v", p.build.Job, p.next.Decision)
	}
}

func (p buildAndNext) at(now time.Time) {
	p.t.Helper()
	must(p.t, p.advance(now, mac.Reading{Free: 8 * sched.GiB, FreeAtNormal: 8 * sched.GiB, Pressure: mac.PressureNormal}))
}

func (p buildAndNext) waitsForAWindowAfter(back time.Time) {
	p.t.Helper()
	for since := time.Duration(0); since < window; since += often {
		if p.at(back.Add(since)); !p.next.Waiting() {
			p.t.Fatalf("the next command started as %q when himem had watched for %v", p.next.Decision.Reason, since)
		}
	}
	if p.at(back.Add(window)); p.next.Waiting() {
		p.t.Error("15 seconds of samples show that the build is idle, and the next command still waits")
	}
}

func TestABuildKeepsItsClaimThroughMissedSamples(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		sinceGrowth time.Duration
		cores       float64
		gap         time.Duration
	}{
		"it grew lately":             {0, 0.15, time.Minute},
		"it is flat, but still busy": {3 * time.Minute, 1.1, time.Minute},
		"the Mac slept":              {0, 1.1, time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			p := besideABuild(t, start, c.sinceGrowth, c.cores)
			p.stop()
			p.waitsForAWindowAfter(start.Add(c.gap))
		})
	}
}

func TestAnIdleBuildIsSeenAlthoughSamplesKeepComingLate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		every int
		late  time.Duration
	}{
		"one in five": {5, 1100 * time.Millisecond},
		"all":         {1, 1100 * time.Millisecond},
		"all by far":  {1, longGap},
		"all by 40 s": {1, 40 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			p := besideABuild(t, start, 0, 0.15)
			p.build.Estimate.Duration = time.Hour
			p.stop()
			at := start
			for i := 1; p.next.Waiting() && i < 20; i++ {
				at = p.server.next
				if i%c.every == 0 {
					at = at.Add(c.late)
				}
				p.at(at)
			}
			if waited := at.Sub(start); p.next.Waiting() || waited < window || waited > 2*window+2*c.late {
				t.Errorf("after %v, the next command waits: %t", waited, p.next.Waiting())
			}
		})
	}
}

type sampledBuild struct {
	samples
	state.Job
	used mac.Usage
	now  time.Time
}

func newSampledBuild(sinceGrowth time.Duration) *sampledBuild {
	b := &sampledBuild{now: time.Now(), used: mac.Usage{ID: mac.ID{PID: 1, Start: 1}}}
	b.Started, b.GrewAt, b.ProgressAt = b.now.Add(-sinceGrowth), b.now.Add(-sinceGrowth), b.now
	return b
}

func (b *sampledBuild) sample(after time.Duration, cores float64) {
	b.now = b.now.Add(after)
	b.used.CPU += time.Duration(cores * float64(after))
	if late := after - often; late > time.Second {
		b.late(&b.Job, b.now, b.now.Add(-late))
	}
	b.observe(&b.Job, b.now, 10, []mac.Usage{b.used})
}

func TestDemandFallsAlthoughSamplesKeepComingLate(t *testing.T) {
	for _, seconds := range [][]int{{2}, {8}, {12}, {32}, {16, 14}, {24, 6}, {2, 16}, {18, 2, 2, 2, 2, 2, 2}} {
		b := newSampledBuild(0)
		for range 10 {
			b.sample(often, 8)
		}
		slowed := b.now
		for i := 0; b.now.Sub(slowed) < 3*time.Minute; i++ {
			b.sample(time.Duration(seconds[i%len(seconds)])*time.Second, 0.5)
		}
		if b.Demand > 1 {
			t.Errorf("samples after %v seconds, repeated: three minutes after a build dropped from 8 cores to 0.5, himem counts %.1f", seconds, b.Demand)
		}
	}
}

func TestABuildStaysBusyThroughASecondStall(t *testing.T) {
	for _, c := range []struct{ watched, stall time.Duration }{
		{10 * time.Second, 10 * time.Second},
		{6 * time.Second, 20 * time.Second},
		{often, time.Minute},
	} {
		b := newSampledBuild(3 * time.Minute)
		for range 10 {
			b.sample(often, 1.1)
		}
		b.sample(time.Minute, 0)
		for range c.watched / often {
			b.sample(often, 1.1)
		}
		b.sample(c.stall, 0)
		if idle := b.now.Sub(b.ProgressAt); b.Demand < 1 || idle > 0 {
			t.Errorf("stalled again for %v after %v: himem counts %.2f cores and %v without progress for a build that was busy whenever it watched", c.stall, c.watched, b.Demand, idle)
		}
	}
}

func TestWorkDuringAStallCounts(t *testing.T) {
	for _, c := range []struct{ stall, watched time.Duration }{
		{10 * time.Second, 6 * time.Second},
		{20 * time.Second, 4 * time.Second},
		{time.Minute, often},
	} {
		b := newSampledBuild(3 * time.Minute)
		for range 10 {
			b.sample(often, 2.5)
		}
		for stalls := 1; stalls <= 20; stalls++ {
			b.sample(c.stall, 2.5)
			for range c.watched / often {
				if b.sample(often, 0.15); b.Demand < 1 {
					t.Fatalf("himem counts %.2f cores after %d stalls of %v in which the build used 2.5", b.Demand, stalls, c.stall)
				}
			}
		}
	}
	b := newSampledBuild(0)
	if b.sample(9*time.Second, 4); b.Demand < 3.9 {
		t.Errorf("the first sample of a job came late: himem counts %.1f cores for one that used 4", b.Demand)
	}
}

func TestAnIdleHelperIsLeftBehindAlthoughSamplesKeepComingLate(t *testing.T) {
	now := time.Now()
	j := &job{exited: true}
	j.PID, j.Started, j.GrewAt, j.ProgressAt = 5, now, now, now
	s := &server{jobs: map[int]*job{j.PID: j}, log: make(chan state.Run, 1), history: loadHistory("")}
	for n := 1; len(s.jobs) > 0; n++ {
		if n > 3 {
			t.Fatalf("still counted as running after %d late samples", n)
		}
		at := now.Add(time.Duration(n) * 40 * time.Second)
		j.samples.late(&j.Job, at, at.Add(-38*time.Second))
		s.leftovers(j, at)
	}
}

func TestABuildKeepsItsClaimThroughARestart(t *testing.T) {
	t.Parallel()
	start := time.Now()
	p := besideABuild(t, start.Add(-time.Minute), 0, 0.15)
	p.stop()
	kq, err := unix.Kqueue()
	must(t, err)
	defer unix.Close(kq)
	again := &server{root: p.root, kq: kq, jobs: map[int]*job{}, replies: p.replies, log: p.log, history: p.history}
	again.machine.Machine = p.machine.Machine
	again.restore()
	p.build = again.jobs[p.build.PID]
	if p.build == nil {
		t.Fatal("the new daemon does not know the build")
	}
	again.jobs[p.next.PID] = p.next
	p.server = again
	p.waitsForAWindowAfter(time.Now())
}

func TestABuildLeftBehindKeepsItsReservationThroughMissedSamples(t *testing.T) {
	t.Parallel()
	start := time.Now()
	p := besideABuild(t, start, 0, 0.15)
	p.build.exited = true
	p.advanceAfterWork(start.Add(often/5), 0.15)
	p.advanceAfterWork(start.Add(often*3/10), 0.15)
	p.stop()
	p.at(p.server.next)
	p.at(p.server.next)
	p.waitsForAWindowAfter(start.Add(time.Minute))
}

func TestSwappingCountsAcrossMissedSamples(t *testing.T) {
	now := time.Now()
	for name, c := range map[string]struct {
		gap     time.Duration
		swapped sched.Bytes
		short   bool
	}{
		"as fast as before": {40 * time.Second, sched.GiB, true},
		"it subsided":       {40 * time.Second, 200 * sched.MiB, false},
		"a slow trickle":    {time.Hour, sched.GiB, false},
	} {
		var m machine
		m.update(now, mac.Reading{Pressure: mac.PressureWarning})
		m.update(now.Add(10*time.Second), mac.Reading{Pressure: mac.PressureWarning, SwapOut: 512 * sched.MiB})
		if !m.MemoryShort {
			t.Fatal(name, "memory was not short before the gap")
		}
		m.update(now.Add(10*time.Second+c.gap), mac.Reading{Pressure: mac.PressureWarning, SwapOut: 512*sched.MiB + c.swapped})
		if m.MemoryShort != c.short {
			t.Errorf("%s: %d MiB in %v, memory short: %t", name, c.swapped/sched.MiB, c.gap, m.MemoryShort)
		}
	}
}
