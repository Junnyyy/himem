package daemon

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const neverAProcess = 1 << 30

func savedState(lastLooked time.Time) state.State {
	running := state.Job{Command: "make build", Family: "make", Agent: "Codex", Decision: sched.Decision{Start: true, Reason: sched.Alone, Room: sched.GiB}}
	running.PID, running.Session, running.Highest = neverAProcess, "4711/17", 6*sched.GiB
	running.Estimate = sched.Estimate{Memory: 2 * sched.GiB}
	running.Submitted, running.Started = lastLooked.Add(-time.Minute), lastLooked.Add(-50*time.Second)
	running.Keys = sched.Keys{Command: "first/build", Family: "first/family/make", Folder: "folder"}
	waiting := state.Job{Command: "make test", Decision: sched.Decision{Reason: sched.Behind}}
	waiting.PID, waiting.Submitted = neverAProcess+1, lastLooked.Add(-20*time.Second)
	return state.State{Version: state.Version, Updated: lastLooked, Jobs: []state.Job{running, waiting}}
}

func restarted(t *testing.T, root string, booted time.Time) *server {
	t.Helper()
	kq, err := unix.Kqueue()
	must(t, err)
	t.Cleanup(func() { unix.Close(kq) })
	s := &server{root: root, kq: kq, booted: booted, jobs: map[int]*job{}, history: loadHistory(root + "/history.json")}
	s.machine.Machine = sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}
	s.restore()
	return s
}

func loggedRuns(t *testing.T, root string) (runs []state.Run) {
	t.Helper()
	data, _ := os.ReadFile(root + "/runs.jsonl")
	for line := range bytes.Lines(data) {
		var r state.Run
		must(t, json.Unmarshal(line, &r))
		runs = append(runs, r)
	}
	return runs
}

func TestANewDaemonLogsWhatTheLastOneDidNotSeeEnd(t *testing.T) {
	lastLooked := time.Now().Add(-time.Hour).Round(0)
	for name, c := range map[string]struct {
		booted    time.Time
		restarted bool
	}{
		"the Mac restarted":      {lastLooked.Add(time.Minute), true},
		"only himem had stopped": {lastLooked.Add(-time.Minute), false},
	} {
		root := t.TempDir()
		must(t, replace(root+"/state.json", savedState(lastLooked)))
		if s := restarted(t, root, c.booted); len(s.jobs) != 0 {
			t.Errorf("%s: it still counts %d jobs", name, len(s.jobs))
		}
		runs := loggedRuns(t, root)
		if len(runs) != 2 {
			t.Fatalf("%s: %d rows", name, len(runs))
		}
		for _, r := range runs {
			if r.Lost == nil || !r.Lost.Seen.Equal(lastLooked) || r.Lost.Restarted() != c.restarted || r.Exit != -1 {
				t.Errorf("%s: %+v, lost %+v", name, r, r.Lost)
			}
		}
		ran, waited := runs[0], runs[1]
		if ran.Family != "make" || ran.Stopped || !ran.Incomplete || ran.Wait != 10*time.Second || ran.Duration != 50*time.Second || ran.Peak != 6*sched.GiB ||
			ran.Estimate.Memory != 2*sched.GiB || ran.StartReason != sched.Alone || ran.StartRoom != sched.GiB || ran.Session != "4711/17" || !ran.First {
			t.Errorf("%s: the command that ran: %+v", name, ran)
		}
		if !waited.Stopped || waited.Wait != 20*time.Second || waited.Reason != sched.Behind || waited.Duration != 0 || waited.Peak != 0 {
			t.Errorf("%s: the command that waited: %+v", name, waited)
		}
	}
}

func TestALostCommandIsLoggedOnce(t *testing.T) {
	root, lastLooked := t.TempDir(), time.Now().Add(-time.Hour)
	saved := savedState(lastLooked)
	must(t, replace(root+"/state.json", saved))
	for range 2 {
		restarted(t, root, lastLooked)
	}
	if runs := loggedRuns(t, root); len(runs) != 2 {
		t.Errorf("a daemon that died before it published a new state left %d rows, want 2", len(runs))
	}

	root = t.TempDir()
	must(t, replace(root+"/state.json", saved))
	ended := &job{Job: saved.Jobs[0]}
	s := &server{root: root, log: make(chan state.Run, 1)}
	s.record(ended, lastLooked.Add(time.Second), sched.Run{Duration: time.Minute, Clean: true})
	close(s.log)
	writeRuns(root+"/runs.jsonl", s.log)
	restarted(t, root, lastLooked)
	runs := loggedRuns(t, root)
	if len(runs) != 2 || runs[0].Lost != nil || runs[1].Command != "make test" {
		t.Errorf("a command that himem saw end counts as lost too: %+v", runs)
	}
}

func TestARestartKeepsACommandThatStillRuns(t *testing.T) {
	root := t.TempDir()
	saved := savedState(time.Now())
	me, err := mac.ReadUsage(os.Getpid())
	must(t, err)
	saved.Jobs[0].PID, saved.Jobs[0].ProcessStart = me.PID, me.Start
	must(t, replace(root+"/state.json", saved))
	s := restarted(t, root, time.Time{})
	if j := s.jobs[me.PID]; j == nil || j.Waiting() || j.Highest != saved.Jobs[0].Highest {
		t.Errorf("the new daemon does not know it: %+v", j)
	}
	if runs := loggedRuns(t, root); len(runs) != 1 || runs[0].PID == me.PID {
		t.Errorf("logged: %+v", runs)
	}
}

func TestANewProcessWithTheSamePIDIsAnotherCommand(t *testing.T) {
	root := t.TempDir()
	saved := savedState(time.Now())
	saved.Jobs[0].PID, saved.Jobs[0].ProcessStart, saved.Jobs[0].Slowed = os.Getpid(), 1, true
	must(t, replace(root+"/state.json", saved))
	if s := restarted(t, root, time.Time{}); len(s.jobs) != 0 {
		t.Error("it took another process for the command")
	}
	if runs := loggedRuns(t, root); len(runs) != 2 || runs[0].PID != os.Getpid() || !runs[0].Slowed {
		t.Errorf("logged: %+v", runs)
	}
}

func TestWhatALostCommandTeaches(t *testing.T) {
	lastLooked, now := time.Now().Add(-20*24*time.Hour), time.Now()
	for name, c := range map[string]struct {
		unscheduled bool
		now         time.Time
		learned     bool
	}{
		"its memory":                              {false, now, true},
		"nothing if it ran unscheduled":           {true, now, false},
		"nothing 30 days after himem last looked": {false, now.Add(11 * 24 * time.Hour), false},
	} {
		root := t.TempDir()
		saved := savedState(lastLooked)
		if c.unscheduled {
			saved.Jobs[0].Estimate, saved.Jobs[0].Decision = sched.Estimate{}, sched.Decision{}
		}
		must(t, replace(root+"/state.json", saved))
		s := restarted(t, root, now)
		keys := saved.Jobs[0].Keys
		for _, key := range []string{keys.Command, keys.Family} {
			later := s.history.Records[key].Add(sched.Run{Clean: true, Duration: time.Minute}, s.machine.Machine, c.now)
			if got := later.Highest(s.machine.Machine, c.now) >= 6*sched.GiB; got != c.learned {
				t.Errorf("%s: %s learned %v", name, key, got)
			}
		}
	}
}

func TestALostCommandCanOnlyRaiseAnEstimate(t *testing.T) {
	now, mac := time.Now(), sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}
	clean := sched.Run{Peak: 2 * sched.GiB, Cores: 1, Duration: time.Minute, Clean: true}
	for highest, want := range map[sched.Bytes]sched.Bytes{100 * sched.MiB: clean.Peak, 6 * sched.GiB: 6 * sched.GiB} {
		root := t.TempDir()
		saved := savedState(now.Add(-time.Hour))
		saved.Jobs[0].Highest = highest
		keys := saved.Jobs[0].Keys
		h := loadHistory("")
		h.Learn(keys, clean, mac, now.Add(-2*time.Hour))
		delete(h.Seen, keys.Folder)
		must(t, replace(root+"/state.json", saved))
		must(t, replace(root+"/history.json", h))

		restarted(t, root, now)
		h = loadHistory(root + "/history.json")
		if e := h.Estimate(keys, mac, now); e.Most != want || e.Memory < clean.Peak || e.Duration != clean.Duration || !slices.Equal(e.Times[:2], []time.Duration{time.Minute, 0}) {
			t.Errorf("after a lost run that had reached %d MiB: %+v, want at most %d MiB", highest/sched.MiB, e, want/sched.MiB)
		}
		if _, seen := h.Seen[keys.Folder]; seen {
			t.Error("the next run in the folder no longer counts as the first")
		}
	}
}

func TestADaemonStartsWithoutAUsableState(t *testing.T) {
	for name, text := range map[string]string{"empty": "", "cut off": `{"Version":1,"Jobs":[{"PID":7`, "zeros": "\x00\x00\x00\x00"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := files(t)
			must(t, os.WriteFile(root+"/state.json", []byte(text), 0600))
			must(t, Run(root, time.Millisecond))
			var now state.State
			if !readJSON(root+"/state.json", &now) || len(now.Jobs) != 0 {
				t.Error("it did not write a new state", now)
			}
			if runs := loggedRuns(t, root); len(runs) != 0 {
				t.Errorf("it logged %+v", runs)
			}
		})
	}
}
