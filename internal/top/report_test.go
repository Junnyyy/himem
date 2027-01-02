package top

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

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
	if !strings.Contains(text, "ok    all is well") || strings.Count(text, `"Command":"cargo test","Family"`) != 6 {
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
