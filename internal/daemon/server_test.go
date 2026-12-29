package daemon

import (
	"os"
	"runtime"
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

func TestMissedSample(t *testing.T) {
	now := time.Now()
	j := &job{keys: keys{Command: "test"}, exited: true}
	j.PID = 999999
	j.Started = now.Add(-time.Hour)
	s := server{jobs: map[int]*job{j.PID: j}, next: now.Add(-time.Minute), history: loadHistory("")}
	if err := s.sample(now); err != nil {
		t.Fatal(err)
	}
	if !j.samples.missed || len(s.history.Records) != 0 {
		t.Fatal("missed interval trained the model")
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
	must(t, replace(path, history{Version: 7, Records: map[string]sched.Record{"new": {}}, Seen: map[string]time.Time{}}))
	if h := loadHistory(path); len(h.Records) > 0 {
		t.Fatal("read newer history")
	}
	must(t, os.WriteFile(path, []byte(`{"Version":1,"Records":{"partial":{}}`), 0600))
	if h := loadHistory(path); len(h.Records) > 0 {
		t.Fatal("read partial history")
	}
}
