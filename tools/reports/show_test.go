package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func at(after time.Duration, command string, wait, ran time.Duration) state.Run {
	return state.Run{
		Command: command, Submitted: afternoon.Add(after), Wait: wait,
		Estimate: sched.Estimate{Memory: 4 * sched.GiB}, Run: sched.Run{Peak: 6 * sched.GiB, Duration: ran},
	}
}

func TestShowNamesWhatHeldTheMemory(t *testing.T) {
	waited := at(0, "pnpm test", 5*time.Minute, time.Minute)
	waited.Reason = sched.NeedsMemory
	_, _, store, name := added(t, reportText(t, made, nil, "",
		at(-time.Minute, "cargo build", 0, 10*time.Minute),
		at(-time.Hour, "go vet", 0, time.Minute),
		waited,
		at(2*time.Hour, "make", 0, time.Minute)))

	_, got, _ := strings.Cut(shown(t, store, name, ""), "\nLONGEST WAITS\n")
	want := "29 Dec 15:00:00  pnpm test, expected 4.0 GB, highest 6.0 GB, waited 5m0s. Other agent commands hold the memory it needs, or will need it.\n" +
		"  meanwhile: cargo build, expected 4.0 GB, highest 6.0 GB\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestShowCountsWhatStillRan(t *testing.T) {
	waited := at(0, "pnpm test", 5*time.Minute, time.Minute)
	waited.Reason = sched.NeedsMemory
	now := &state.State{
		Version: state.Version, Updated: afternoon.Add(3 * time.Hour), Machine: sched.Machine{CPUs: 8, RAM: 16 * sched.GiB},
		Jobs: []state.Job{{Command: "cargo build", Job: sched.Job{
			Submitted: afternoon.Add(-time.Minute), Started: afternoon.Add(-time.Minute),
			Estimate: sched.Estimate{Memory: 4 * sched.GiB}, Highest: 7 * sched.GiB,
		}}},
	}
	_, _, store, name := added(t, reportText(t, made, now, "", waited))
	if got := shown(t, store, name, ""); !strings.Contains(got, "meanwhile: cargo build, expected 4.0 GB, highest 7.0 GB") {
		t.Error(got)
	}
	if got := shown(t, store, name, "29 Dec 17:00"); !strings.Contains(got, "cargo build") {
		t.Error(got)
	}
}

func TestShowNamesACommandThatStillWaits(t *testing.T) {
	now := &state.State{
		Version: state.Version, Updated: afternoon.Add(2 * time.Hour), Machine: sched.Machine{CPUs: 8, RAM: 16 * sched.GiB},
		Jobs: []state.Job{{Command: "pnpm test", Decision: sched.Decision{Reason: sched.NeedsMemory}, Job: sched.Job{
			Submitted: afternoon, Estimate: sched.Estimate{Memory: 4 * sched.GiB},
		}}},
	}
	unscheduled := at(-10*time.Minute, "gradle build", 0, time.Hour)
	unscheduled.Unscheduled, unscheduled.Estimate = true, sched.Estimate{}
	_, _, store, name := added(t, reportText(t, made, now, "", unscheduled))
	got := shown(t, store, name, "")
	for _, want := range []string{
		"himem last wrote this at 29 Dec 17:00:00",
		"29 Dec 15:00:00  pnpm test, expected 4.0 GB, still waited after 2h0m0s. Other agent commands hold the memory",
		"meanwhile: gradle build, not scheduled by himem, highest 6.0 GB",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if got := shown(t, store, name, "29 Dec 16:30"); !strings.Contains(got, "not yet") || !strings.Contains(got, "pnpm test") {
		t.Error(got)
	}
}

func TestShowMeasuresAcrossAClockChange(t *testing.T) {
	summer, winter := time.FixedZone("", -5*3600), time.FixedZone("", -6*3600)
	now := &state.State{
		Version: state.Version, Updated: time.Date(2026, 11, 1, 1, 10, 0, 0, winter), Machine: sched.Machine{CPUs: 8, RAM: 16 * sched.GiB},
		Jobs: []state.Job{{Command: "cargo test", Decision: sched.Decision{Reason: sched.NeedsMemory}, Job: sched.Job{
			Submitted: time.Date(2026, 11, 1, 1, 20, 0, 0, summer), Estimate: sched.Estimate{Memory: 2 * sched.GiB},
		}}},
	}
	_, _, store, name := added(t, reportText(t, time.Date(2026, 11, 1, 1, 10, 0, 0, time.UTC), now, ""))
	if got := shown(t, store, name, ""); !strings.Contains(got, "1 Nov 00:20:00  cargo test, expected 2.0 GB, still waited after 50m0s") {
		t.Error(got)
	}
	if got := shown(t, store, name, "1 Nov 01:10"); !strings.Contains(got, "1 Nov 00:20:00  50m0s") {
		t.Error(got)
	}
}

func TestShowSaysWhatAnOlderHimemDidNotLog(t *testing.T) {
	old := at(0, "make", 0, time.Minute)
	old.Pressure, old.Peak = 1, 0
	blank := at(time.Second, "go vet", 0, time.Minute)
	full := at(2*time.Second, "go build", 0, time.Minute)
	full.Pressure, full.Free, full.LowestFree = 1, 3*sched.GiB, 2*sched.GiB
	traced := full
	traced.Submitted = full.Submitted.Add(time.Second)
	traced.Elsewhere, traced.CompressorShare, traced.HighestCompressorShare = 3*sched.GiB/2, 31, 58
	missed := full
	missed.Submitted, missed.Incomplete = traced.Submitted.Add(time.Second), true
	_, _, store, name := added(t, reportText(t, made, nil, "", old, blank, full, traced, missed))

	var got []string
	for _, line := range strings.Split(strings.TrimSpace(shown(t, store, name, "29 Dec 15:00")), "\n")[1:] {
		got = append(got, strings.Join(strings.Fields(line)[7:17], " "))
	}
	want := []string{
		"- - - - - - - normal nominal -",
		"6.0 - - - - - - - - -",
		"6.0 0.0 3.0 2.0 - - 0.0 normal nominal no",
		"6.0 1.5 3.0 2.0 31 58 0.0 normal nominal no",
		"6.0 - 3.0 2.0 - - 0.0 normal nominal no",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := shown(t, store, name, ""); !strings.Contains(got, "2 of the 5 commands that ran have no record of free memory, swap, or slowdown") {
		t.Error(got)
	}

	_, _, store, name = added(t, "himem report, "+"29 December 2026, 15:00\nRUNS, x\n")
	if got := shown(t, store, name, ""); !strings.HasPrefix(got, "himem unknown on unknown, cores unknown, memory unknown, macOS unknown.") {
		t.Error(got)
	}
}

func TestShowSaysWhyACommandStarted(t *testing.T) {
	alone := at(0, "make", time.Minute, time.Minute)
	alone.Reason, alone.StartReason, alone.StartRoom = sched.NeedsApps, sched.Alone, -sched.GiB
	now := &state.State{
		Version: state.Version, Updated: afternoon.Add(2 * time.Minute), Machine: sched.Machine{CPUs: 8, RAM: 16 * sched.GiB},
		Jobs: []state.Job{{Command: "go build", Decision: sched.Decision{Start: true, Reason: sched.Fits, Room: 5 * sched.GiB}, Job: sched.Job{
			Submitted: afternoon.Add(time.Minute), Started: afternoon.Add(time.Minute), Estimate: sched.Estimate{Memory: sched.GiB},
		}}},
	}
	_, _, store, name := added(t, reportText(t, made, now, "", alone, at(time.Second, "go vet", 0, time.Minute)))
	var got []string
	for _, line := range strings.Split(strings.TrimSpace(shown(t, store, name, "29 Dec 15:00")), "\n")[1:] {
		fields := strings.Fields(line)
		got = append(got, strings.Join(fields[len(fields)-5:], " "))
	}
	if want := []string{"- apps alone -1.0 make", "- - - go vet", "- fits 5.0 go build"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestShowAroundATime(t *testing.T) {
	_, _, store, name := added(t, reportText(t, made, nil, "",
		at(-time.Hour, "go build", 0, 46*time.Minute),
		at(-time.Hour, "go vet", 0, 44*time.Minute),
		at(15*time.Minute, "cargo test", time.Minute, time.Minute),
		at(16*time.Minute, "make", 0, time.Minute),
		at(-20*time.Minute, "swift build", 10*time.Minute, 0)))

	var got []string
	for _, line := range strings.Split(strings.TrimSpace(shown(t, store, name, "29 Dec 15:00")), "\n")[1:] {
		fields := strings.Fields(line)
		got = append(got, strings.Join(fields[len(fields)-2:], " "))
	}
	if want := "go build,swift build,cargo test"; strings.Join(got, ",") != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestShowFindsTheYear(t *testing.T) {
	newYear := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	eve := at(0, "make", 0, time.Minute)
	eve.Submitted = time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	_, _, store, name := added(t, reportText(t, newYear, nil, "", eve))
	if got := shown(t, store, name, "31 Dec 23:00"); !strings.Contains(got, "31 Dec 23:00:00") {
		t.Error(got)
	}
}

func TestShowRefuses(t *testing.T) {
	_, _, store, name := added(t, reportText(t, made, nil, ""))
	for _, c := range []struct{ name, when, want string }{
		{"../" + name, "", "not a path"},
		{"absent", "", "no saved report"},
		{name, "Tuesday", `"29 Dec 15:00"`},
	} {
		var out strings.Builder
		if err := show(&out, store, c.name, c.when); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v", c.name, c.when, err)
		}
	}
	if shown(t, store, name+".json", "") != shown(t, store, name, "") {
		t.Error("the name with .json differs")
	}
}
