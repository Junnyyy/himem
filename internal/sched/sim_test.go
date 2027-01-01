package sched

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const seeds, manySeeds = 8, 48

var (
	himem     = arm{name: "Decide", decide: func(_ *world, s Snapshot) []Decision { return Decide(s) }}
	noControl = arm{name: "no control", decide: startUpTo(math.MaxInt)}
	twoAtOnce = arm{name: "two at a time", decide: startUpTo(2)}
)

func startUpTo(limit int) func(*world, Snapshot) []Decision {
	return func(w *world, s Snapshot) (verdicts []Decision) {
		running, position := 0, 0
		for _, t := range w.tasks {
			if !t.Waiting() && !t.server() {
				running++
			}
		}
		for _, j := range s.Jobs {
			switch {
			case !j.Waiting():
			case running < limit:
				running++
				verdicts = append(verdicts, Decision{PID: j.PID, Start: true})
			default:
				position++
				verdicts = append(verdicts, Decision{PID: j.PID, Position: position})
			}
		}
		return verdicts
	}
}

var alternatives = []arm{
	himem.with("full 30-day peak", func(a *arm) { a.expect = peakTimes(4.0 / 3) }),
	himem.with("half 30-day peak", func(a *arm) { a.expect = peakTimes(2.0 / 3) }),
	himem.with("no 30-day peak", func(a *arm) { a.expect = peakTimes(0) }),
	himem.with("margin 1.1", func(a *arm) { a.expect = marginOf(func(Bytes) float64 { return 1.1 }) }),
	himem.with("margin 1 + 1/(2n)", func(a *arm) { a.expect = marginOf(func(n Bytes) float64 { return 1 + 1/float64(2*n) }) }),
	himem.with("margin 1 + 1/n", func(a *arm) { a.expect = marginOf(func(n Bytes) float64 { return 1 + 1/float64(n) }) }),
	himem.with("unknown 2 GiB", func(a *arm) { a.expect = unknownIs(2*GiB, 7.5) }),
	himem.with("unknown 4 GiB", func(a *arm) { a.expect = unknownIs(4*GiB, 7.5) }),
	himem.with("unknown 4 cores", func(a *arm) { a.expect = unknownIs(3*GiB, 4) }),
	himem.with("unknown 10 cores", func(a *arm) { a.expect = unknownIs(3*GiB, 10) }),
	himem.with("unknown <= room/2", func(a *arm) { a.adjust = halfTheRoom }),
	himem.with("core limit 1.2", func(a *arm) { a.machine = func(m *Machine) { m.CPUs = 8 } }),
	himem.with("core limit 2.1", func(a *arm) { a.machine = func(m *Machine) { m.CPUs = 14 } }),
	himem.with("floor 0.5 GiB", func(a *arm) { a.machine = func(m *Machine) { m.Free += GiB / 2 } }),
	himem.with("floor 1.5 GiB", func(a *arm) { a.machine = func(m *Machine) { m.Free -= GiB / 2 } }),
}

func (a arm) with(name string, change func(*arm)) arm {
	a.name = name
	change(&a)
	return a
}

func peakTimes(factor float64) func(Machine, Record, Record, time.Time) Estimate {
	return func(m Machine, command, family Record, now time.Time) Estimate {
		e := Expect(m, command, family, now)
		if len(command.Runs) > 0 {
			command.Peaks = slices.Clone(command.Peaks)
			for i := range command.Peaks {
				command.Peaks[i].Bytes = Bytes(float64(command.Peaks[i].Bytes) * factor)
			}
			e.Memory = Expect(m, command, family, now).Memory
		}
		return e
	}
}

func marginOf(margin func(runs Bytes) float64) func(Machine, Record, Record, time.Time) Estimate {
	return func(m Machine, command, family Record, now time.Time) Estimate {
		e := Expect(m, command, family, now)
		n := Bytes(len(command.Runs))
		if n == 0 {
			n = Bytes(len(family.Runs))
		}
		if n > 0 {
			e.Memory, e.Most = Bytes(float64(e.Memory)*margin(n)), Bytes(float64(e.Most)*margin(n))
		}
		return e
	}
}

func unknownIs(memory Bytes, cores float64) func(Machine, Record, Record, time.Time) Estimate {
	return func(m Machine, command, family Record, now time.Time) Estimate {
		e := Expect(m, command, family, now)
		if len(command.Runs) == 0 && len(family.Runs) == 0 {
			e.Memory, e.Cores = max(memory, command.high(now)), cores
			e.Most = e.Memory
		}
		return e
	}
}

func halfTheRoom(s Snapshot, j *Job) {
	if j.Estimate.runs() == 0 && !slices.ContainsFunc(s.Jobs, func(k Job) bool { return !k.Waiting() && k.progressing(s.Machine, s.Now) }) {
		j.Estimate.Memory = max(GiB/2, min(j.Estimate.Memory, Room(s)/2))
	}
}

var orders = []arm{
	himem.with("arrival", func(a *arm) { a.arrival = true }),
	himem.with("arrival, 4x off", func(a *arm) { a.arrival, a.adjust = true, runTimesOff(4) }),
	himem.with("turns", func(a *arm) {}),
	himem.with("turns, 2x off", func(a *arm) { a.adjust = runTimesOff(2) }),
	himem.with("turns, 4x off", func(a *arm) { a.adjust = runTimesOff(4) }),
	himem.with("knows run times", func(a *arm) { a.decide = shortestFirst }),
}

func shortestFirst(w *world, s Snapshot) []Decision {
	s.Turns.Jobs = maps.Clone(s.Turns.Jobs)
	for _, t := range w.tasks {
		if t.Waiting() {
			turn := s.Turns.of(t.Job)
			turn.Tagged, turn.Tag = true, t.length*(t.cost.work+t.tests.work)
			s.Turns.Jobs[t.PID] = turn
		}
	}
	return Decide(s)
}

func runTimesOff(factor float64) func(Snapshot, *Job) {
	return func(_ Snapshot, j *Job) {
		off := math.Pow(factor, 2*rand.New(rand.NewPCG(uint64(j.PID), 0)).Float64()-1)
		wrong := func(d time.Duration) time.Duration { return time.Duration(float64(d) * off) }
		j.Estimate.Duration = wrong(j.Estimate.Duration)
		for i, d := range j.Estimate.Times {
			j.Estimate.Times[i] = wrong(d)
		}
	}
}

func simulateAll(arms []arm, scenarios []scenario, seeds int) [][][]outcome {
	all := make([][][]outcome, len(arms))
	defer debug.SetGCPercent(debug.SetGCPercent(5000))
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(1 << 30))
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, a := range arms {
		all[i] = make([][]outcome, len(scenarios))
		for k, sc := range scenarios {
			all[i][k] = make([]outcome, seeds)
			for seed := range seeds {
				wg.Go(func() {
					slots <- struct{}{}
					all[i][k][seed] = simulate(sc, a, uint64(seed))
					<-slots
				})
			}
		}
	}
	return all
}

type spread []float64

func spreadOf(runs []outcome, include func(result) bool, value func(result) float64) (s spread) {
	for _, o := range runs {
		for _, r := range o.results {
			if include(r) {
				s = append(s, value(r))
			}
		}
	}
	slices.Sort(s)
	return s
}

func (s spread) at(q float64) float64 {
	if len(s) == 0 {
		return math.NaN()
	}
	return s[int(q*float64(len(s)-1))]
}

func standardError(values []float64) float64 {
	n := float64(len(values))
	var mean, squares float64
	for _, v := range values {
		mean += v / n
	}
	for _, v := range values {
		squares += (v - mean) * (v - mean)
	}
	return math.Sqrt(squares / (n - 1) / n)
}

func perHour(runs []outcome, value func(outcome) float64) (sum float64) {
	for _, o := range runs {
		sum += value(o)
	}
	return sum / float64(len(runs)) / (simTime / 3600)
}

func jobs(o outcome) float64    { return float64(o.finished) }
func worked(o outcome) float64  { return o.work / 60 }
func overRAM(o outcome) float64 { return o.overRAM }
func idled(o outcome) float64   { return o.idle }
func waited(r result) float64   { return r.wait }
func everyone(result) bool      { return true }

func TestSimulation(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	arms := []arm{noControl, twoAtOnce, himem}
	all := simulateAll(arms, scenarios, manySeeds)
	var b strings.Builder
	fmt.Fprintf(&b, "%-22s %-14s %7s %7s %7s %7s %9s %7s\n", "scenario", "arm", "jobs/h", "median", "p95", "worst", "over RAM", "idle")
	for k, sc := range scenarios {
		for i, a := range arms {
			runs := all[i][k]
			waits := spreadOf(runs, everyone, waited)
			fmt.Fprintf(&b, "%-22s %-14s %7.0f %7.0f %7.0f %7.0f %9.0f %7.1f\n", sc.name, a.name,
				perHour(runs, jobs), waits.at(0.5), waits.at(0.95), waits.at(1), perHour(runs, overRAM), perHour(runs, idled))
		}
		two, ours := all[1][k], all[2][k]
		if got, limit := perHour(ours, overRAM), max(60, perHour(two, overRAM)/2); got > limit {
			t.Errorf("%s: %.0f s/h over RAM, want at most %.0f", sc.name, got, limit)
		}
		if got, want := perHour(ours, jobs), 0.7*perHour(two, jobs); got < want {
			t.Errorf("%s: %.0f jobs/h, want at least %.0f", sc.name, got, want)
		}
		if worst := spreadOf(ours, everyone, waited).at(1); worst > overdue.Seconds() {
			t.Errorf("%s: a command waited %.0f s", sc.name, worst)
		}
	}
	t.Log("waits in s; over RAM and idle while a command waits in s per hour\n" + b.String())
}

func TestAStalledJobInvitesNoOthers(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	tellsStallsApart := himem.with("oracle", func(a *arm) { a.oracle = true })
	full := slices.DeleteFunc(slices.Clone(scenarios), func(sc scenario) bool { return sc.person < 11 })
	all := simulateAll([]arm{tellsStallsApart, himem}, full, manySeeds)
	for k, sc := range full {
		best, ours := perHour(all[0][k], overRAM), perHour(all[1][k], overRAM)
		t.Logf("%s: %.0f s/h over RAM, and %.0f if himem could tell a stalled job from an idle one", sc.name, ours, best)
		if ours > 1.1*best {
			t.Errorf("%s: %.0f s/h over RAM, want at most %.0f", sc.name, ours, 1.1*best)
		}
	}
}

func TestANewCommandOfASmallFamily(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	waitsForItsOwnRuns := himem.with("own runs only", func(a *arm) {
		a.adjust = func(s Snapshot, j *Job) {
			if j.Estimate.runs() == 0 {
				j.Estimate.Most = max(j.Estimate.Most, s.Machine.RAM/64+1)
			}
		}
	})
	staysOpen := himem.with("stays open", func(a *arm) {
		a.decide = func(_ *world, s Snapshot) []Decision {
			for i, j := range s.Jobs {
				if !j.Waiting() && j.peak() > s.Machine.laneSize() {
					s.Jobs[i].Estimate.Most = 0
				}
			}
			return Decide(s)
		}
	})
	check := kind{
		name: "check", full: cost{0.1, 0.6}, partial: cost{0.1, 0.5}, fullShare: 0.5,
		cores: 0.6, shape: ramp(0.3), weight: 4, newArguments: 0.8,
	}
	target := kind{
		name: "make", full: cost{4, 60}, partial: cost{0.1, 2},
		cores: 0.9, shape: ramp(0.5), weight: 1, newArguments: 1,
	}
	checks := append(slices.Clone(mixed), check)
	targets := slices.Repeat([]session{{kinds: []kind{target}, smallUntilRebase: true}}, 10)
	workloads := []scenario{
		{name: "8 GB, new checks", person: 8, servers: idleServers, sessions: lone(8, checks...)},
		{name: "11 GB, new checks", person: 11, servers: idleServers, sessions: lone(8, checks...)},
		{name: "8 GB, targets turn large", person: 8, sessions: append(lone(2, mixed...), targets...), rebase: true},
		{name: "11 GB, targets turn large", person: 11, sessions: append(lone(2, mixed...), targets...), rebase: true},
	}
	all := simulateAll([]arm{waitsForItsOwnRuns, himem, staysOpen}, workloads, manySeeds)
	for k, sc := range workloads {
		meanWait := func(runs []outcome) (mean float64) {
			waits := spreadOf(runs, func(r result) bool { return r.kind == check.name }, waited)
			for _, w := range waits {
				mean += w / float64(len(waits))
			}
			return mean
		}
		before, ours, open := all[0][k], all[1][k], all[2][k]
		t.Logf("%-26s %4.0f jobs/h and %4.0f s/h over RAM, a check waits %3.0f s; if only its own runs count %4.0f, %4.0f and %3.0f; if the allowance stays open %4.0f and %4.0f", sc.name,
			perHour(ours, jobs), perHour(ours, overRAM), meanWait(ours), perHour(before, jobs), perHour(before, overRAM), meanWait(before), perHour(open, jobs), perHour(open, overRAM))
		margin := 1.1
		if sc.rebase {
			margin = 1.5
		}
		limit := margin*perHour(before, overRAM) + 5
		if got := perHour(ours, overRAM); got > limit {
			t.Errorf("%s: %.0f s/h over RAM, want at most %.0f", sc.name, got, limit)
		}
		if got := perHour(open, overRAM); sc.rebase && got < 2*limit {
			t.Errorf("%s: %.0f s/h over RAM with an allowance that stays open, so this workload no longer shows why it closes", sc.name, got)
		}
		if got, limit := meanWait(ours), 0.6*meanWait(before); got > limit {
			t.Errorf("%s: a check waits %.0f s, want at most %.0f", sc.name, got, limit)
		}
	}
}

func TestALongRunKeepsItsClaimUntilALatePeak(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	knowsPeaks := himem.with("knows peaks", func(a *arm) { a.peaks = true })
	arms := []arm{twoAtOnce, knowsPeaks, himem}
	all := simulateAll(arms, longRuns, manySeeds)
	shareOfTwoAtOnce := map[string]float64{"long builds, 11 GB": 1, "one core, 11 GB": 0.25}
	for k, sc := range longRuns {
		for i, a := range arms {
			runs := all[i][k]
			t.Logf("%-18s %-13s %4.0f jobs/h, 95th percentile wait %4.0f s, %4.0f s/h over RAM", sc.name, a.name,
				perHour(runs, jobs), spreadOf(runs, everyone, waited).at(0.95), perHour(runs, overRAM))
		}
		if share, limited := shareOfTwoAtOnce[sc.name]; limited {
			if got, limit := perHour(all[2][k], overRAM), share*perHour(all[0][k], overRAM); got > limit {
				t.Errorf("%s: %.0f s/h over RAM, want at most %.0f", sc.name, got, limit)
			}
		}
	}
}

func TestARareLargeTestDoesNotHoldBackTheOthers(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	fullPeak := himem.with("full family peak", func(a *arm) {
		a.expect = func(m Machine, command, family Record, now time.Time) Estimate {
			e := Expect(m, command, family, now)
			if len(command.Runs) == 0 {
				e.Memory = e.Most
			}
			return e
		}
	})
	var mixes []scenario
	for _, share := range []float64{0.02, 0.1} {
		mixes = append(mixes, scenario{name: fmt.Sprintf("%.0f %% large", 100*share), person: 6, sessions: append(lone(4, testsWithLarge(share)), lone(3, mixed...)...)})
	}
	arms := []arm{twoAtOnce, fullPeak, himem}
	all := simulateAll(arms, mixes, manySeeds)
	for k, mix := range mixes {
		for i, a := range arms {
			runs := all[i][k]
			t.Logf("%-12s %-17s %4.0f jobs/h, 95th percentile wait %4.0f s, %4.0f s/h over RAM", mix.name, a.name,
				perHour(runs, jobs), spreadOf(runs, everyone, waited).at(0.95), perHour(runs, overRAM))
		}
		if got, want := perHour(all[2][k], jobs), 1.05*perHour(all[1][k], jobs); got < want {
			t.Errorf("%s: %.0f jobs/h, want at least %.0f", mix.name, got, want)
		}
		if got, limit := perHour(all[2][k], overRAM), 2*perHour(all[1][k], overRAM); got > limit {
			t.Errorf("%s: %.0f s/h over RAM, want at most %.0f", mix.name, got, limit)
		}
	}
}

func familyAfter(runs int) func(Machine, Record, Record, time.Time) Estimate {
	return func(m Machine, command, family Record, now time.Time) Estimate {
		if len(family.Runs) < runs {
			family = Record{}
		}
		return Expect(m, command, family, now)
	}
}

func TestOneRunOfAFamilyIsEnough(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	arms := []arm{
		himem.with("five runs", func(a *arm) { a.expect = familyAfter(5) }),
		himem.with("three runs", func(a *arm) { a.expect = familyAfter(3) }),
		himem,
	}
	worlds := append(slices.Clone(scenarios), newProjects...)
	all := simulateAll(arms, worlds, manySeeds)
	totals := make([]struct{ jobs, overRAM float64 }, len(arms))
	for k, sc := range worlds {
		for i, a := range arms {
			runs := all[i][k]
			totals[i].jobs += perHour(runs, jobs)
			totals[i].overRAM += perHour(runs, overRAM)
			t.Logf("%-26s %-10s %4.0f jobs/h, 95th percentile wait %4.0f s, %5.0f s/h over RAM", sc.name, a.name,
				perHour(runs, jobs), spreadOf(runs, everyone, waited).at(0.95), perHour(runs, overRAM))
		}
	}
	for i, a := range arms {
		t.Logf("%-26s %-10s %4.0f jobs/h, %33.0f s/h over RAM", "all", a.name, totals[i].jobs, totals[i].overRAM)
	}
	if three, one := totals[1], totals[2]; one.jobs < three.jobs || one.overRAM > three.overRAM {
		t.Errorf("one run: %.0f jobs/h and %.0f s/h over RAM, three runs: %.0f and %.0f", one.jobs, one.overRAM, three.jobs, three.overRAM)
	}
}

func TestAlternatives(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	all := simulateAll(append([]arm{himem}, alternatives...), scenarios, seeds)
	for _, table := range []struct {
		title string
		cell  func(base, runs []outcome) float64
	}{
		{"jobs per hour, change in %", func(base, runs []outcome) float64 {
			return 100 * (perHour(runs, jobs)/perHour(base, jobs) - 1)
		}},
		{"seconds per hour over RAM, change", func(base, runs []outcome) float64 {
			return perHour(runs, overRAM) - perHour(base, overRAM)
		}},
		{"95th percentile wait in s, change", func(base, runs []outcome) float64 {
			return spreadOf(runs, everyone, waited).at(0.95) - spreadOf(base, everyone, waited).at(0.95)
		}},
	} {
		var b strings.Builder
		fmt.Fprintf(&b, "%-18s %6s %5s", "", "mean", "+-")
		for k := range scenarios {
			fmt.Fprintf(&b, " %5s", fmt.Sprintf("S%d", k+1))
		}
		for i, a := range alternatives {
			mean, cells := 0.0, ""
			perSeed := make([]float64, seeds)
			for k := range scenarios {
				base, runs := all[0][k], all[i+1][k]
				v := table.cell(base, runs)
				mean += v / float64(len(scenarios))
				cells += fmt.Sprintf(" %5.0f", v)
				for n := range seeds {
					perSeed[n] += table.cell(base[n:n+1], runs[n:n+1]) / float64(len(scenarios))
				}
			}
			fmt.Fprintf(&b, "\n%-18s %6.1f %5.1f%s", a.name, mean, standardError(perSeed), cells)
		}
		t.Logf("%s\n%s", table.title, b.String())
	}
}

func TestOrders(t *testing.T) {
	if testing.Short() {
		t.Skip("simulates many hours")
	}
	bursts := slices.DeleteFunc(slices.Clone(scenarios), func(sc scenario) bool {
		return !strings.Contains(sc.name, "once") && !strings.Contains(sc.name, "burst")
	})
	all := simulateAll(orders, bursts, seeds)
	var b strings.Builder
	fmt.Fprintf(&b, "%-20s %-18s %6s %5s %5s | %-21s | %-21s | %-21s | %s\n", "", "", "", "", "over", "lone sessions", "bursting session", "position got worse", "worst")
	fmt.Fprintf(&b, "%-20s %-18s %6s %5s %5s | %4s %4s %5s %5s | %4s %4s %5s %5s | %6s %6s %7s | %s\n", "scenario", "order", "jobs/h", "work", "RAM",
		"p50", "p95", "slow", "p95", "p50", "p95", "slow", "p95", "lone", "burst", "times", "wait")
	for k, sc := range bursts {
		isBurst := func(r result) bool { return sc.sessions[r.session].subagents[1] > 0 }
		isLone := func(r result) bool { return !isBurst(r) }
		p95 := func(order int) float64 { return spreadOf(all[order][k], isLone, waited).at(0.95) }
		for order := 2; order < len(orders); order++ {
			if p95(order) > 0.6*p95(0) {
				t.Errorf("%s, %s: a lone command waits %.0f s, and %.0f s in order of arrival", sc.name, orders[order].name, p95(order), p95(0))
			}
		}
		for i, a := range orders {
			runs := all[i][k]
			fmt.Fprintf(&b, "%-20s %-18s %6.0f %5.0f %5.0f", sc.name, a.name, perHour(runs, jobs), perHour(runs, worked), perHour(runs, overRAM))
			for _, who := range []func(result) bool{isLone, isBurst} {
				waits := spreadOf(runs, who, waited)
				slow := spreadOf(runs, func(r result) bool { return who(r) && r.run > 0 }, func(r result) float64 { return (r.wait + r.run) / r.run })
				fmt.Fprintf(&b, " | %4.0f %4.0f %5.1f %5.1f", waits.at(0.5), waits.at(0.95), slow.at(0.5), slow.at(0.95))
			}
			worse := func(who func(result) bool) (share, times float64) {
				queued := spreadOf(runs, func(r result) bool { return who(r) && r.wait > 1 }, func(r result) float64 { return float64(r.overtaken) })
				for _, n := range queued {
					share += min(1, n)
					times += n
				}
				return 100 * share / float64(len(queued)), times / float64(len(queued))
			}
			lone, _ := worse(isLone)
			burst, _ := worse(isBurst)
			_, times := worse(everyone)
			fmt.Fprintf(&b, " | %5.0f%% %5.0f%% %7.1f | %4.0f\n", lone, burst, times, spreadOf(runs, everyone, waited).at(1))
		}
	}
	t.Log("waits in s; slow is (wait + run) / run\n" + b.String())
}
