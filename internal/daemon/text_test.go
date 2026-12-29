package daemon

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/words"
)

func TestMessages(t *testing.T) {
	argv := []string{"/bin/cargo", "test", "--token", "SECRET"}
	if got := display(argv); got != "cargo test" {
		t.Fatal(got)
	}
	for _, a := range []string{"https://bot:SECRET@example.com/app.git", "--token=x", "\nrun", "user:pass@host=x", "-p", "+nightly", "sandbox", "test --key"} {
		if got := display([]string{"cargo", a, "SECRET"}); got != "cargo" {
			t.Errorf("showed %q", got)
		}
	}
	all := fmt.Sprint(messages, Notices(argv))
	if bad := words.Denial.FindString(all); bad != "" || strings.Contains(strings.ToLower(all), "secret") {
		t.Errorf("%q in %s", bad, all)
	}
	if !strings.Contains(Notices(argv).Unscheduled, "starting") {
		t.Error("fail-open without starting")
	}
	for _, reason := range []sched.Reason{sched.Alone, sched.Settled, sched.Small, sched.Fits, sched.Early} {
		if text := startText("make", reason, time.Millisecond, false, false, true, true); text != "" {
			t.Errorf("instant start: %s", text)
		}
		for _, short := range []bool{true, false} {
			for _, busy := range []bool{true, false} {
				s := startText("make", reason, time.Minute, true, short, busy, false)
				if !strings.Contains(s, "starting") || strings.Contains(s, "no other") {
					t.Errorf("wrong start: %s", s)
				}
			}
		}
	}
	for _, reason := range []sched.Reason{sched.NeedsApps, sched.NeedsMac, sched.NeedsMemory, sched.NeedsCores, sched.TooHot, sched.MemoryShort, sched.Behind, sched.NotItsTurn} {
		d := sched.Decision{Position: 1, Reason: reason}
		lines := queueText("make", d, 2, time.Second, true)
		if len(lines) != 3 || !strings.Contains(lines[0], "position 1 of 2 for now") || words.Why(reason) == "" || !strings.Contains(lines[1], "because") {
			t.Error(lines)
		}
		d.Wait = 40 * time.Second
		if got := queueText("make", d, 2, time.Minute, false); len(got) != 1 || !strings.Contains(got[0], "about 40s") {
			t.Error(got)
		}
	}
}

func TestNoticeCadence(t *testing.T) {
	var at time.Duration
	for _, s := range []int{1, 30, 60, 120, 240, 360} {
		at = nextNotice(at)
		if at != time.Duration(s)*time.Second {
			t.Fatal(at)
		}
	}
}
