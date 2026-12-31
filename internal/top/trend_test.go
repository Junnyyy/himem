package top

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

func earlierByLabel(t *testing.T, lines []string) map[string]string {
	t.Helper()
	found := map[string]string{}
	in := false
	for _, line := range lines {
		label, dots, ok := strings.Cut(strings.TrimSpace(uncoded(line)), " ago  ")
		if in && ok {
			found[label] = dots
		}
		in = in || strings.Contains(line, "Earlier")
	}
	if !in {
		t.Fatalf("no past in\n%s", strings.Join(lines, "\n"))
	}
	return found
}

func at(s state.State, ago time.Duration) state.State {
	s.Updated = noon.Add(-ago)
	return s
}

func TestEarlierLeavesOutWhatHimemDidNotSee(t *testing.T) {
	s := example(t, "typical")
	var states []state.State
	for ago := 10 * time.Minute; ago >= 0; ago -= state.SampledAtRest {
		if ago <= 7*time.Minute && ago >= 4*time.Minute {
			continue
		}
		states = append(states, at(s, ago))
	}
	lines := earlierByLabel(t, shown(s, trendOf(states...), 100, 50))
	for _, minute := range []string{"<1m", "1m", "2m", "7m", "8m", "9m"} {
		if !strings.Contains(lines[minute], "⣿") {
			t.Errorf("%s ago has a hole between two samples: %q", minute, lines[minute])
		}
	}
	for _, minute := range []string{"4m", "5m", "11m"} {
		if line, ok := lines[minute]; ok {
			t.Errorf("%s ago was not seen, and yet: %q", minute, line)
		}
	}
}

func TestEarlierShowsAnIdleProcessorAsSeen(t *testing.T) {
	s := example(t, "quiet")
	if got := earlierByLabel(t, shown(s, trendOf(at(s, time.Minute), s), 100, 40))["<1m"]; !strings.HasSuffix(got, " ⡅") {
		t.Errorf("no dot for zero cores in %q", got)
	}
}

func TestEarlierShowsMemoryTooSmallForTheScaleAsSeen(t *testing.T) {
	s := example(t, "quiet")
	s.Machine.RAM, s.Machine.Free = 512*sched.GiB, 504*sched.GiB
	states := trendOf(at(s, 45*time.Second), at(s, 30*time.Second), at(s, 15*time.Second), s)
	if got := strings.TrimSpace(earlierByLabel(t, shown(s, states, 40, 40))["<1m"]); got != "⡇" {
		t.Errorf("4 samples of 8 of 512 GB are not 4 dots: %q", got)
	}
}

func TestEarlierTellsAgentsFromAppsWithoutColour(t *testing.T) {
	s := example(t, "typical")
	var states []state.State
	for ago := 2 * time.Minute; ago >= 0; ago -= 15 * time.Second {
		states = append(states, at(s, ago))
	}
	lines := shown(s, trendOf(states...), 100, 40)
	past, now := []rune(lineWith(t, lines, " 1m ago")), []rune(lineWith(t, lines, "    now  "))
	for i, r := range now[:70] {
		if r == '▓' && now[i+1] == '▓' && past[i] == '⣿' || r == '█' && now[i-1] == '█' && past[i] != '⣿' {
			t.Errorf("column %d is %q now and was %q", i, r, past[i])
		}
	}
}

func TestClockSetBackForgetsThePast(t *testing.T) {
	s := example(t, "typical")
	if past := trendOf(at(s, 0), at(s, time.Hour)); len(past) != 1 || !past[0].at.Equal(noon.Add(-time.Hour)) {
		t.Errorf("it kept a future: %v", past)
	}
}

func TestDashboardForgetsAStateThatWasOld(t *testing.T) {
	now := time.Now()
	dir := himemDir(t, encode(t, examples.All(now.Add(-20 * time.Minute))["quiet"]))
	d := dashboard{dir: dir}
	d.frame(now, 100, 40)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), encode(t, examples.All(now)["typical"]), 0o600); err != nil {
		t.Fatal(err)
	}
	d.frame(now, 100, 40)
	if lines := earlierByLabel(t, d.lines); len(lines) != 1 || lines["<1m"] == "" {
		t.Errorf("it shows times before it was opened: %v", lines)
	}
}

func TestDashboardRemembersWhatItRead(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	s := examples.All(now)["typical"]
	dir := himemDir(t, encode(t, s))
	d := dashboard{dir: dir}
	d.frame(now, 100, 40)
	before := len(earlierByLabel(t, d.lines))

	s.Updated = now.Add(80 * time.Second)
	s.Jobs[1].Footprint = 6 * sched.GiB
	if err := os.WriteFile(filepath.Join(dir, "state.json"), encode(t, s), 0o600); err != nil {
		t.Fatal(err)
	}
	d.frame(s.Updated, 100, 40)
	if after := len(earlierByLabel(t, d.lines)); before != 1 || after != 2 {
		t.Errorf("%d and then %d minutes, want 1 and 2:\n%s", before, after, strings.Join(d.lines, "\n"))
	}
	if again := d.frame(s.Updated, 100, 40); again != "" {
		t.Errorf("nothing changed, and yet: %q", again)
	}
	if tick := d.frame(s.Updated.Add(time.Second), 100, 40); strings.ContainsAny(tick, "⣿⠉▓█") {
		t.Errorf("the clock alone redrew a scale: %q", tick)
	}
}
