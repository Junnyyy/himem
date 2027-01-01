package daemon

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func files(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp(t.TempDir(), ".himem")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"queue", "daemon.lock"} {
		if err := os.WriteFile(root+"/"+name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Mkfifo(root+"/bell", 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bin", "run", "real"} {
		if err := os.Mkdir(root+"/"+name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func eventually(t *testing.T, why string, ok func() bool) {
	t.Helper()
	end := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(end) {
			t.Fatal("timed out waiting for " + why)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestIdleLockSurvivesGC(t *testing.T) {
	t.Parallel()
	root := files(t)
	done := make(chan error, 1)
	const idle = time.Second
	start := time.Now()
	go func() { done <- Run(root, idle) }()
	var first state.State
	eventually(t, "initial state", func() bool { return readJSON(root+"/state.json", &first) })
	runtime.GC()
	if err := Run(root, idle); err != unix.EWOULDBLOCK {
		t.Fatal("second daemon", err)
	}
	select {
	case err := <-done:
		if err != nil || time.Since(start) < idle {
			t.Fatal(err, time.Since(start))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("daemon stayed alive")
	}
	var last state.State
	if !readJSON(root+"/state.json", &last) || !last.Updated.Equal(first.Updated) {
		t.Fatal("idle daemon republished")
	}
}

func TestARunWithMissedSamplesCanOnlyRaiseAnEstimate(t *testing.T) {
	now, mac := time.Now(), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB, Free: 8 * sched.GiB}
	known := sched.Run{Peak: sched.GiB, Cores: 1, Duration: time.Minute, Clean: true}
	for highest, want := range map[sched.Bytes]sched.Bytes{100 * sched.MiB: sched.GiB, 3 * sched.GiB: 3 * sched.GiB} {
		keys := sched.KeysOf(true, "make build", "make")
		j := &job{keys: keys, exited: true}
		j.PID, j.Started, j.Highest = 999999, now.Add(-time.Hour), highest
		s := server{jobs: map[int]*job{j.PID: j}, next: now.Add(-time.Minute), history: loadHistory("")}
		s.machine.Machine = mac
		s.history.Learn(keys, known, mac, now.Add(-2*time.Hour))
		must(t, s.sample(now))
		if len(s.jobs) != 0 {
			t.Fatal("still running")
		}
		if e := s.history.Estimate(keys, mac, now); e.Most != want || e.Duration != known.Duration {
			t.Errorf("after a run that reached %d MiB: at most %d MiB for %v, want %d MiB for %v", highest/sched.MiB, e.Most/sched.MiB, e.Duration, want/sched.MiB, known.Duration)
		}
	}
}

func TestAnUnscheduledJobCanStallToo(t *testing.T) {
	now := time.Now()
	for age, want := range map[time.Duration]bool{time.Minute: false, 6 * time.Minute: true} {
		stalled, next := &job{}, &job{}
		stalled.PID = 41
		stalled.bypass(now.Add(-age))
		stalled.Highest, stalled.Footprint, stalled.Demand = 4*sched.GiB, 4*sched.GiB, .05
		stalled.ProgressAt, stalled.GrewAt = now.Add(-20*time.Second), now.Add(-20*time.Second)
		next.PID, next.Submitted, next.Place, next.Estimate = 42, now, now, sched.Estimate{Memory: 3 * sched.GiB, Cores: 2}
		s := &server{jobs: map[int]*job{41: stalled, 42: next}, replies: map[int]int{42: -1}}
		s.machine.Machine = sched.Machine{CPUs: 10, RAM: 16 * sched.GiB, MemoryShort: true}
		if d := sched.Decide(s.snapshot(now, []*job{stalled, next}))[0]; d.Start != want {
			t.Errorf("beside an unscheduled job that stalled %v after its start: %+v", age, d)
		}
	}
}

func TestWaitingExecReservesNothing(t *testing.T) {
	now := time.Now()
	j := &job{}
	j.PID = 42
	j.Estimate.Memory = 4 * sched.GiB
	s := server{jobs: map[int]*job{42: j}}
	s.event(mac.Event{PID: 42, Exec: true}, now)
	if j.Waiting() || !j.unscheduled || j.Estimate.Memory != 0 || len(s.snapshot(now, []*job{j}).Jobs) > 0 {
		t.Fatal(j)
	}
	j.Demand = 1
	if got := s.snapshot(now, []*job{j}).Jobs[0]; got.Estimate.Cores != 1 || got.Estimate.Memory != 0 {
		t.Fatal(got)
	}
}

func TestStaleState(t *testing.T) {
	t.Parallel()
	root := files(t)
	u, err := mac.ReadUsage(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	old := state.Job{ProcessStart: u.Start - 1}
	old.PID = u.PID
	for _, version := range []int{state.Version, state.Version + 1} {
		if err := replace(root+"/state.json", state.State{Version: version, Jobs: []state.Job{old}}); err != nil {
			t.Fatal(err)
		}
		if err := replace(root+"/history.json", history{Version: 99}); err != nil {
			t.Fatal(err)
		}
		if err := Run(root, time.Millisecond); err != nil {
			t.Fatal(err)
		}
		var saved state.State
		if !readJSON(root+"/state.json", &saved) || saved.Version != state.Version || len(saved.Jobs) != 0 {
			t.Fatal(saved)
		}
	}
}

func TestQueueOrdersBySessionAndChargesGrants(t *testing.T) {
	now := time.Now()
	s := server{jobs: make(map[int]*job), replies: make(map[int]int)}
	s.machine.Machine = sched.Machine{RAM: 16 * sched.GiB, CPUs: 10, Free: 4 * sched.GiB}
	var list []*job
	for i, session := range []string{"a", "a", "b"} {
		pipe := make([]int, 2)
		must(t, unix.Pipe(pipe))
		defer unix.Close(pipe[0])
		defer unix.Close(pipe[1])
		j := new(job)
		j.PID = i + 10
		j.Session = session
		j.Submitted = now.Add(time.Duration(i) * time.Millisecond)
		j.Place = j.Submitted
		j.notice = now.Add(time.Second)
		j.Estimate = sched.Estimate{Memory: 3 * sched.GiB, Cores: 2, Duration: time.Minute}
		s.jobs[j.PID] = j
		s.replies[j.PID] = pipe[1]
		list = append(list, j)
	}
	s.schedule(now, list[:1])
	s.schedule(now.Add(time.Second), list)
	if list[1].Decision.Position != 2 || list[2].Decision.Position != 1 {
		t.Fatal(list[1].Decision, list[2].Decision)
	}
	s.schedule(now.Add(2*time.Second), list[1:])
	if list[2].Waiting() || !list[1].Waiting() || s.turns.Finish["b"] == 0 {
		t.Fatal("grant was not charged to b", s.turns)
	}
}

func TestDamagedHistory(t *testing.T) {
	root := t.TempDir()
	path := root + "/history.json"
	must(t, unix.Mkfifo(path, 0600))
	if h := loadHistory(path); h.Records == nil || h.Seen == nil {
		t.Fatal("invalid fallback")
	}
	must(t, replace(path, history{Version: 7, History: sched.History{Records: map[string]sched.Record{"new": {}}, Seen: map[string]time.Time{}}}))
	if h := loadHistory(path); len(h.Records) > 0 {
		t.Fatal("read newer history")
	}
	must(t, os.WriteFile(path, []byte(`{"Version":1,"Records":{"partial":{}}`), 0600))
	if h := loadHistory(path); len(h.Records) > 0 {
		t.Fatal("read partial history")
	}
}

func TestANewBellDoesNotKeepTheDaemonUp(t *testing.T) {
	t.Parallel()
	root := files(t)
	done := make(chan error, 1)
	go func() { done <- Run(root, time.Second) }()
	var st state.State
	eventually(t, "state", func() bool { return readJSON(root+"/state.json", &st) })
	must(t, os.Remove(root+"/bell"))
	must(t, unix.Mkfifo(root+"/bell", 0600))
	select {
	case err := <-done:
		must(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the daemon waits for the old bell")
	}
}

func TestHistoryForgets(t *testing.T) {
	now, run := time.Now(), sched.Run{Peak: sched.GiB, Duration: time.Minute, Clean: true}
	h := loadHistory("")
	h.Learn(h.identify(1, "/old", []string{"make"}), run, sched.Machine{}, now.Add(-sched.ForgetAfter-time.Hour))
	for i := range sched.MaxRecords * 3 / 2 {
		h.Learn(h.identify(1, "/new", []string{"pytest", strconv.Itoa(i)}), run, sched.Machine{}, now.Add(time.Duration(i-sched.MaxRecords*2)*time.Second))
	}
	if n := max(len(h.Records), len(h.Seen)); n > sched.MaxRecords*5/4 {
		t.Error("a busy daemon keeps", n)
	}
	path := t.TempDir() + "/history.json"
	must(t, replace(path, h))
	h = loadHistory(path)
	if len(h.Records) != sched.MaxRecords || len(h.Seen) != sched.MaxRecords {
		t.Error("kept", len(h.Records), len(h.Seen))
	}
	last := h.identify(1, "/new", []string{"pytest", strconv.Itoa(sched.MaxRecords*3/2 - 1)})
	if e := h.Estimate(last, sched.Machine{RAM: 16 * sched.GiB}, now); e.Memory != sched.GiB || e.Duration == 0 {
		t.Error("the newest command is gone", e)
	}
	if k := h.identify(1, "/old", []string{"make"}); len(h.Records[k.Command].Runs) != 0 || !strings.HasPrefix(k.Command, "first/") {
		t.Error("a command from last month is still here")
	}
	h = loadHistory("")
	h.Learn(h.identify(1, "/new", []string{"make"}), sched.Run{Peak: sched.MiB, Duration: time.Second}, sched.Machine{}, now)
	if len(h.Records) != 0 {
		t.Error("an empty record is kept")
	}
}

func TestAnUnwatchedRunOnlyRaises(t *testing.T) {
	now := time.Now()
	s := server{jobs: map[int]*job{}, history: loadHistory("")}
	s.machine.Machine = sched.Machine{RAM: 16 * sched.GiB, CPUs: 10}
	run := func(peak sched.Bytes, gap time.Duration) sched.Record {
		j := &job{keys: sched.Keys{Command: "again/x", Family: "again/family/x"}}
		j.PID, j.Started, j.Highest = 7, now.Add(-time.Minute), peak
		j.samples.last = now.Add(-gap)
		s.jobs[7] = j
		s.finish(j, now)
		return s.history.Records["again/x"]
	}
	run(sched.GiB, time.Second)
	if r := run(sched.MiB, seldom); len(r.Runs) != 1 {
		t.Error("a run that ended long after its last sample counts as a small one", r)
	}
	if r := run(3*sched.GiB, seldom); r.Highest(s.machine.Machine, now) != 3*sched.GiB {
		t.Error("it did not raise the peak", r)
	}
}

func TestAWaitingCommandLearnsFromOneThatEnds(t *testing.T) {
	now := time.Now()
	s := server{jobs: map[int]*job{}, history: loadHistory("")}
	s.machine.Machine = sched.Machine{RAM: 16 * sched.GiB, CPUs: 10}
	add := func(pid int, k sched.Keys) *job {
		j := &job{keys: k}
		j.PID, j.Submitted, j.Estimate.Memory = pid, now, 3*sched.GiB
		s.jobs[pid] = j
		return j
	}
	k := sched.Keys{Command: "first/x", Family: "first/family/x"}
	waiting, restored := add(8, k), add(9, sched.Keys{})
	running := add(7, k)
	running.Started, running.Highest, running.samples.last = now.Add(-time.Minute), 7*sched.GiB, now
	s.finish(running, now)
	if waiting.Estimate.Memory != 7*sched.GiB || waiting.log.Estimate != waiting.Estimate {
		t.Error("it keeps the estimate from its arrival", waiting.Estimate)
	}
	if restored.Estimate.Memory != 3*sched.GiB {
		t.Error("a command that has yet to ring again lost its estimate", restored.Estimate)
	}
}

func TestARetryRemembersTheFailedFirstRun(t *testing.T) {
	now := time.Now()
	m := sched.Machine{RAM: 16 * sched.GiB, CPUs: 10}
	h := loadHistory("")
	for _, name := range []string{"a", "b", "c"} {
		h.Learn(h.identify(1, "/new", []string{"pytest", name}), sched.Run{Peak: 128 * sched.MiB, Cores: 1, Duration: time.Second, Clean: true}, m, now)
	}
	large := []string{"pytest", "large"}
	h.Learn(h.identify(1, "/new", large), sched.Run{Peak: 7 * sched.GiB, Cores: 1, Duration: time.Minute}, m, now)
	if e := h.Estimate(h.identify(1, "/new", large), m, now); e.Memory != 7*sched.GiB {
		t.Errorf("%d MiB", e.Memory/sched.MiB)
	}
}
