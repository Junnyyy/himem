package top

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func lost(r state.Run, seen, booted time.Time) state.Run {
	r.Exit, r.Incomplete, r.Lost = -1, !r.Stopped, &state.Lost{Seen: seen, Booted: booted}
	return r
}

func runsFile(t *testing.T, dir string, runs ...state.Run) {
	t.Helper()
	var text strings.Builder
	for i, r := range runs {
		if i > 0 {
			r.Submitted = noon.Add(time.Duration(i) * time.Hour)
		}
		r.Pressure = max(r.Pressure, mac.PressureNormal)
		if err := json.NewEncoder(&text).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "runs.jsonl"), []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stillRuns(t *testing.T, j *state.Job) {
	t.Helper()
	me, err := mac.ReadUsage(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	j.PID, j.ProcessStart = me.PID, me.Start
}

func report(t *testing.T, dir, home string) string {
	t.Helper()
	var b strings.Builder
	if err := Report(&b, Mac{Model: "Mac16,12", System: "27.2", CPUs: 10, RAM: 16 * sched.GiB}, dir, home, "ok    all is well\n"); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func part(text, heading string) string {
	_, text, _ = strings.Cut(text, "\n"+heading)
	text, _, _ = strings.Cut(text, "\n\n")
	return text + "\n"
}

func TestReport(t *testing.T) {
	test := state.Run{Build: state.Build(), Command: "cargo test", Estimate: sched.Estimate{Memory: 2 * sched.GiB}}
	ran := func(change func(*state.Run)) state.Run {
		r := test
		r.Run = sched.Run{Peak: sched.GiB, Duration: time.Minute}
		change(&r)
		return r
	}
	now := example(t, "names")
	for i := range now.Jobs {
		now.Jobs[i].Session = "7/1"
		stillRuns(t, &now.Jobs[i])
	}
	dir := himemDir(t, encode(t, now))
	runsFile(t, dir,
		ran(func(r *state.Run) { r.StartReason, r.StartRoom = sched.Fits, 3*sched.GiB }),
		ran(func(r *state.Run) {
			r.Wait, r.Reason = 90*time.Second, sched.NeedsMemory
			r.StartReason, r.StartRoom = sched.Alone, sched.GiB
		}),
		ran(func(r *state.Run) { r.Exit, r.SwapOut, r.Slowed = 143, sched.GiB, true }),
		ran(func(r *state.Run) { r.Wait, r.Reason = 30*time.Second, sched.NeedsMemory; r.Peak = 5 * sched.GiB }),
		ran(func(r *state.Run) { r.Incomplete, r.Peak, r.Exit = true, 9*sched.GiB, 1 }),
		state.Run{Build: "older", Command: "cargo test", Stopped: true, Copy: true, Wait: 10 * time.Second, Reason: sched.NotItsTurn, Exit: 143},
		ran(func(r *state.Run) {
			r.Command, r.Pressure, r.Thermal = "make /Users/sam/code/app", mac.PressureCritical, mac.ThermalHeavy
			r.Unscheduled, r.Peak = true, 9*sched.GiB
		}),
		ran(func(r *state.Run) { r.Command, r.Estimate.Memory = "pnpm build", 8*sched.GiB }),
		ran(func(r *state.Run) {
			r.Command, r.Estimate.Memory, r.Elsewhere = "pnpm build", 6*sched.GiB, 4*sched.GiB
		}),
		lost(ran(func(r *state.Run) { r.Duration, r.Peak = time.Second, 7*sched.GiB }), noon.Add(10*time.Hour), noon.Add(11*time.Hour)),
		lost(state.Run{Build: state.Build(), Command: "pnpm build", Stopped: true, Wait: 30 * time.Second, Reason: sched.Behind}, noon.Add(10*time.Hour), noon.Add(11*time.Hour)),
		lost(state.Run{Build: state.Build(), Command: "swift build", StartReason: sched.Fits}, noon.Add(12*time.Hour), noon.Add(11*time.Hour)),
	)
	f, err := os.OpenFile(filepath.Join(dir, "runs.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"Command":"cut o`)
	f.Close()

	text := report(t, dir, "/Users/sam")
	golden(t, "report-summary.txt", "SUMMARY"+part(text, "SUMMARY")+"\nCOMMANDS"+part(text, "COMMANDS"))
	if strings.Contains(text, "/Users/sam") {
		t.Error("it names the person's folder")
	}
	for _, j := range now.Jobs {
		if strings.Contains(text, j.Folder) || strings.Contains(text, filepath.Base(j.Folder)) {
			t.Error("it names the folder", j.Folder)
		}
	}
	if !strings.Contains(text, "ok    all is well") || strings.Count(text, `"Command":"cargo test","Family"`) != 7 {
		t.Error("something is missing in", text)
	}
	if !strings.Contains(text, " on Mac16,12, 10 cores, 16.0 GB, macOS 27.2\n") {
		t.Error("the Mac is missing in", text)
	}
	if s := part(text, "STATE"); !json.Valid([]byte(s)) {
		t.Error("not JSON: ", s)
	}
}

func TestReportCountsFarUnder(t *testing.T) {
	const half = sched.GiB / 2
	for name, c := range map[string]struct {
		estimate, peak, elsewhere sched.Bytes
		change                    func(*state.Run)
		under, explained          int
	}{
		"far under":                  {estimate: 8 * sched.GiB, peak: sched.GiB, under: 1},
		"half of the estimate":       {estimate: 8 * sched.GiB, peak: 4 * sched.GiB},
		"just under half":            {estimate: 8 * sched.GiB, peak: 4*sched.GiB - 1, under: 1},
		"1 GB less":                  {estimate: sched.GiB + half, peak: half, under: 1},
		"just under 1 GB less":       {estimate: sched.GiB + half, peak: half + 1},
		"work elsewhere explains it": {estimate: 8 * sched.GiB, peak: sched.GiB, elsewhere: 3 * sched.GiB, under: 1, explained: 1},
		"work elsewhere does not":    {estimate: 8 * sched.GiB, peak: sched.GiB, elsewhere: 3*sched.GiB - 1, under: 1},
		"never sampled":              {estimate: 8 * sched.GiB},
		"incomplete":                 {estimate: 8 * sched.GiB, peak: sched.GiB, change: func(r *state.Run) { r.Incomplete = true }},
		"unscheduled":                {estimate: 8 * sched.GiB, peak: sched.GiB, change: func(r *state.Run) { r.Unscheduled = true }},
		"stopped":                    {estimate: 8 * sched.GiB, peak: sched.GiB, change: func(r *state.Run) { r.Stopped = true }},
	} {
		r := state.Run{Command: "make", Estimate: sched.Estimate{Memory: c.estimate}, Run: sched.Run{Peak: c.peak, Elsewhere: c.elsewhere}}
		if c.change != nil {
			c.change(&r)
		}
		var b strings.Builder
		Digest(&b, []state.Run{r}, "")
		for _, want := range []string{
			fmt.Sprintf("  %d: used less than half of the memory that himem expected, and at least 1 GB less\n", c.under),
			fmt.Sprintf("  %d: did so while free memory fell for another reason, such as work in Docker\n", c.explained),
		} {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s: no %q in\n%s", name, want, b.String())
			}
		}
	}
}

func TestReportNamesWhatRanWhenHimemStopped(t *testing.T) {
	now := example(t, "typical")
	now.Updated = time.Date(2001, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range now.Jobs {
		j := &now.Jobs[i]
		j.Submitted = now.Updated.Add(-time.Minute)
		if !j.Waiting() {
			j.Started = j.Submitted.Add(10 * time.Second)
		}
	}
	summary := part(report(t, himemDir(t, encode(t, now)), ""), "SUMMARY")
	for _, want := range []string{"1 Jan 12:00:00", "running for 50s, highest 2.1 GB: cargo build", "waiting for 1m00s: xcodebuild test"} {
		if !strings.Contains(summary, want) {
			t.Errorf("no %q in\n%s", want, summary)
		}
	}
}

func TestReportTellsARestartOfTheMacFromOneOfHimem(t *testing.T) {
	now := example(t, "typical")
	dir := himemDir(t, encode(t, now))
	for want, booted := range map[string]time.Time{
		"The Mac then restarted, at 29 Dec 12:05:00.":                        noon.Add(5 * time.Minute),
		"The Mac did not restart, but himem wasn't running when they ended.": noon.Add(-time.Hour),
		"It is not known whether the Mac restarted after that.":              {},
	} {
		var b strings.Builder
		if err := Report(&b, Mac{Booted: booted}, dir, "", ""); err != nil {
			t.Fatal(err)
		}
		if got := part(b.String(), "SUMMARY"); !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
		first := "It is not known when this Mac last started."
		if !booted.IsZero() {
			first = "This Mac last started on " + booted.Format("2 January 2006, 15:04 -0700")
		}
		if !strings.Contains(b.String(), "\n"+first+"\n") {
			t.Errorf("no %q in\n%s", first, b.String())
		}
		if s := part(b.String(), "STATE"); !strings.Contains(s, `"Jobs":[]`) {
			t.Error("the state still lists them:", s)
		}
	}
}

func TestReportNamesALostCommandOnce(t *testing.T) {
	now := example(t, "typical")
	dir := himemDir(t, encode(t, now))
	data, err := json.Marshal(now.Lose(now.Jobs[0], noon))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := part(report(t, dir, ""), "SUMMARY"), fmt.Sprintf("  %d: were lost", len(now.Jobs)); !strings.Contains(got, want) {
		t.Errorf("no %q in\n%s", want, got)
	}
}

func TestReportLeavesCommandsToADaemonThatRuns(t *testing.T) {
	now := example(t, "typical")
	dir := himemDir(t, encode(t, now))
	lock, err := os.Create(filepath.Join(dir, "daemon.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(now.Lose(now.Jobs[0], noon.Add(-time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	starting := report(t, dir, "")
	var s state.State
	if err := json.Unmarshal([]byte(part(starting, "STATE")), &s); err != nil || len(s.Jobs) != len(now.Jobs)-1 {
		t.Errorf("a daemon that starts has logged one of %d jobs, and the state still has %d, %v", len(now.Jobs), len(s.Jobs), err)
	}
	if err := os.Remove(filepath.Join(dir, "runs.jsonl")); err != nil {
		t.Fatal(err)
	}
	for booted, want := range map[time.Time]bool{noon.Add(-time.Hour): false, noon.Add(time.Minute): true} {
		var b strings.Builder
		if err := Report(&b, Mac{Booted: booted}, dir, "", ""); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), "did not see"); got != want {
			t.Errorf("the Mac started at %s: lost commands %v, want %v", booted.Format(time.TimeOnly), got, want)
		}
	}
}

func TestReportSeparatesARestartOfHimemFromALaterOneOfTheMac(t *testing.T) {
	runs := []state.Run{
		lost(state.Run{Command: "make a"}, noon, noon.Add(time.Hour)),
		lost(state.Run{Command: "make b"}, noon, noon.Add(-time.Hour)),
	}
	for range 2 {
		var b strings.Builder
		lostRuns(&b, runs)
		before, after, _ := strings.Cut(b.String(), "The Mac then restarted")
		if !strings.Contains(before, "did not restart") || !strings.Contains(before, "make b") || !strings.Contains(after, "make a") {
			t.Error(b.String())
		}
		slices.Reverse(runs)
	}
}

func TestReportKeepsTheKeysOfCommandsPrivate(t *testing.T) {
	now := example(t, "typical")
	now.Jobs = now.Jobs[:1]
	stillRuns(t, &now.Jobs[0])
	now.Jobs[0].Keys = sched.Keys{Command: "again/digest", Family: "again/family/digest", Folder: "digest"}
	if got := part(report(t, himemDir(t, encode(t, now)), ""), "STATE"); strings.Contains(got, "digest") || !strings.Contains(got, now.Jobs[0].Command) {
		t.Error(got)
	}
}

func TestReportOfABrokenHimem(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "gone")
	damaged := himemDir(t, []byte("{bad"))
	closed := himemDir(t, nil)
	runsFile(t, closed, state.Run{Command: "make"})
	if err := os.Chmod(filepath.Join(closed, "runs.jsonl"), 0); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{
		absent: "himem has not seen a command end yet.", damaged: "state.json is damaged", closed: "runs.jsonl exists but cannot be read",
	} {
		if text := report(t, dir, "/Users/sam"); !strings.Contains(text, want) || !strings.Contains(text, "all is well") {
			t.Errorf("no %q in %s", want, text)
		}
	}
}
