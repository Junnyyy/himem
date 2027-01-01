package daemon

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func TestCalibration(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/runs.jsonl"
	if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	rows := make(chan state.Run, keepRuns+80)
	for i := range cap(rows) {
		rows <- state.Run{Wait: time.Duration(i)}
	}
	close(rows)
	writeRuns(path, rows)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
	if len(lines) != keepRuns {
		t.Fatal(len(lines))
	}
	for i, b := range lines {
		var c state.Run
		if err := json.Unmarshal(b, &c); err != nil || c.Wait != time.Duration(i+80) {
			t.Fatal(i, c, err)
		}
	}
}

func TestCalibrationDoesNotBlock(t *testing.T) {
	path := t.TempDir() + "/runs.jsonl"
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	s := server{log: make(chan state.Run, 1)}
	j := new(job)
	j.Started = time.Now()
	s.record(j, time.Now(), sched.Run{})
	s.record(j, time.Now(), sched.Run{})
	close(s.log)
	writeRuns(path, s.log)
}

func TestTheLogHoldsTheLastMomentsOfARun(t *testing.T) {
	now := time.Now()
	s := server{jobs: map[int]*job{}, root: t.TempDir(), log: make(chan state.Run, 1), history: loadHistory("")}
	s.machine.Machine = sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}
	j := &job{}
	j.PID, j.Started = 1<<30, now
	s.jobs[j.PID] = j
	must(t, s.advance(now, mac.Reading{Free: 4 * sched.GiB, SwapOut: 9 * sched.GiB, Pressure: mac.PressureNormal}))
	j.exited = true
	must(t, s.advance(now.Add(time.Second), mac.Reading{Free: sched.GiB, SwapOut: 10 * sched.GiB, Pressure: mac.PressureWarning}))
	if row := <-s.log; row.Free != 4*sched.GiB || row.LowestFree != sched.GiB || row.SwapOut != sched.GiB || row.Pressure != mac.PressureWarning {
		t.Errorf("%+v", row)
	}
}

func TestTheLogHoldsTheCompressorShare(t *testing.T) {
	for name, c := range map[string]struct {
		shares         []int
		first, highest int
	}{
		"it rose and fell":          {[]int{30, 58, 41}, 30, 58},
		"macOS gave none at first":  {[]int{0, 35}, 0, 35},
		"macOS stopped giving them": {[]int{35, 0}, 35, 35},
		"macOS never gave one":      {[]int{0, 0}, 0, 0},
	} {
		var j job
		for _, share := range c.shares {
			j.logReading(mac.Reading{CompressorShare: share})
		}
		if j.log.CompressorShare != c.first || j.log.HighestCompressorShare != c.highest {
			t.Errorf("%s: %d%% at the start and %d%% at most", name, j.log.CompressorShare, j.log.HighestCompressorShare)
		}
	}
}

func TestTheLogTellsALatePeakFromAnEarlyOne(t *testing.T) {
	start := time.Now()
	s := server{log: make(chan state.Run, 1)}
	j := &job{}
	j.Started = start
	footprint := func(second int) sched.Bytes {
		if second >= 600 {
			return 4 * sched.GiB
		}
		return min(sched.GiB, sched.Bytes(second)*50*sched.MiB)
	}
	for second := 2; second <= 620; second += 2 {
		u := mac.Usage{ID: mac.ID{PID: 1}, CPU: time.Duration(3*second) * time.Second, Footprint: footprint(second)}
		j.samples.observe(&j.Job, start.Add(time.Duration(second)*time.Second), 10, []mac.Usage{u})
	}
	end := start.Add(620 * time.Second)
	s.record(j, end, j.samples.result(j.Job, end, true, sched.Machine{}))
	steps := (<-s.log).Growth
	if len(steps) < 3 || len(steps) > 8 {
		t.Fatal(steps)
	}
	if last := steps[len(steps)-1]; last != (state.Growth{After: 600 * time.Second, CPU: 1800 * time.Second, Highest: 4 * sched.GiB}) {
		t.Error("the peak:", last)
	}
	if before := steps[len(steps)-2]; before.After > 22*time.Second || before.Highest < sched.GiB*2/3 || before.Highest > sched.GiB {
		t.Error("before the peak:", before)
	}
}

func TestTheLogLeavesOutWhatAnIdleHelperSaw(t *testing.T) {
	now := time.Now()
	s := server{jobs: map[int]*job{}}
	s.log, s.history = make(chan state.Run, 1), loadHistory("")
	j := &job{exited: true}
	j.PID, j.Started = 1<<30, now
	s.jobs[j.PID] = j
	j.logReading(mac.Reading{Free: 4 * sched.GiB, SwapOut: sched.GiB})
	s.leftovers(j, now.Add(time.Second))
	j.logReading(mac.Reading{Free: sched.GiB, SwapOut: 2 * sched.GiB})
	s.leftovers(j, now.Add(time.Minute))
	if row := <-s.log; row.Duration != time.Second || row.LowestFree != 4*sched.GiB || row.SwapOut != 0 {
		t.Errorf("%+v", row)
	}
}

func TestTheLogSaysWhyACommandStarted(t *testing.T) {
	now := time.Now()
	s := server{jobs: map[int]*job{}, replies: map[int]int{}, root: t.TempDir(), log: make(chan state.Run, 3), history: loadHistory("")}
	s.machine.Machine = sched.Machine{CPUs: 10, RAM: 16 * sched.GiB}
	for pid, needs := range map[int]sched.Bytes{1<<30 + 1: 2 * sched.GiB, 1<<30 + 2: 3 * sched.GiB, 1<<30 + 3: 9 * sched.GiB} {
		j := &job{}
		j.PID, j.Session, j.Submitted = pid, "4711/17", now
		j.Place = now.Add(time.Duration(pid-1<<30) * time.Millisecond)
		j.Estimate = sched.Estimate{Memory: needs}
		s.jobs[pid], s.replies[pid] = j, -1
	}
	must(t, s.advance(now, mac.Reading{Free: 10 * sched.GiB, Pressure: mac.PressureNormal}))
	for _, j := range s.jobs {
		s.finish(j, now.Add(time.Second))
	}
	close(s.log)
	got := map[sched.Reason][]sched.Bytes{}
	for row := range s.log {
		got[row.StartReason] = append(got[row.StartReason], row.StartRoom)
		if row.Session != "4711/17" {
			t.Errorf("session %q", row.Session)
		}
	}
	slices.Sort(got[sched.Fits])
	want := map[sched.Reason][]sched.Bytes{sched.Fits: {7 * sched.GiB, 9 * sched.GiB}, "": {0}}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("room by start reason: %v, want %v", got, want)
	}
}
