package top

import (
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

var someApps = mac.Apps{Largest: []mac.App{
	{Name: "Browser", Footprint: 8800 * sched.MiB}, {Name: "Design Studio", Footprint: 3400 * sched.MiB},
	{Name: "Chat", Footprint: 1300 * sched.MiB}, {Name: "Notes", Footprint: 900 * sched.MiB},
}}

func TestAppsAreNamedOnlyWhenTheyHoldSomeoneBack(t *testing.T) {
	for _, c := range []struct {
		reason sched.Reason
		starts bool
		named  bool
	}{
		{sched.NeedsApps, false, true}, {sched.MemoryShort, false, true}, {sched.MemoryShort, true, false},
		{sched.NeedsMemory, false, false}, {sched.NeedsMac, false, false}, {sched.Behind, false, false}, {sched.TooHot, false, false},
	} {
		s := example(t, "typical")
		s.Jobs = s.Jobs[len(s.Jobs)-1:]
		s.Jobs[0].Decision.Reason, s.Jobs[0].Decision.Start = c.reason, c.starts
		v := view{State: s, apps: someApps}
		for name, text := range map[string]string{
			"status": status(v, noon, sam),
			"top":    uncoded(strings.Join(screen(v, nil, noon, 100, 24, false, pen{}), "\n")),
		} {
			if got := strings.Contains(text, "Browser"); got != c.named {
				t.Errorf("%s with %s, starting %v: named %v\n%s", name, c.reason, c.starts, got, text)
			}
		}
	}
}

func TestStatusNamesThreeAppsForThePerson(t *testing.T) {
	s := example(t, "crowded")
	text := status(view{State: s, apps: someApps}, noon, sam)
	whole := strings.Join(strings.Fields(text), " ")
	want := "Your apps using the most memory now: Browser 8.6 GB, Design Studio 3.3 GB, Chat 1.3 GB. " +
		"Only the person at this Mac should quit an app."
	if !strings.Contains(whole, want) || strings.Contains(text, "Notes") {
		t.Errorf("want %q in\n%s", want, text)
	}
	page(t, "apps", text)

	partial := someApps
	partial.UnreadProcesses = 2
	if text := status(view{State: s, apps: partial}, noon, sam); !strings.Contains(strings.Join(strings.Fields(text), " "), "2 of your processes could not be read") {
		t.Errorf("status presents a partial list as whole:\n%s", text)
	}
	if text := status(view{State: s, apps: mac.Apps{UnreadProcesses: 2}}, noon, sam); strings.Contains(text, "apps using") || strings.Contains(text, "could not be read") {
		t.Errorf("status speaks of apps that it could not read:\n%s", text)
	}
}

func TestTopFitsTheAppsToItsWidth(t *testing.T) {
	s := example(t, "crowded")
	for w, want := range map[int]string{
		100: "largest apps  Browser 8.6 GB · Design Studio 3.3 GB · Chat 1.3 GB",
		70:  "largest apps  Browser 8.6 GB · Design Studio 3.3 GB",
		44:  "apps  Browser 8.6 GB",
	} {
		text := uncoded(strings.Join(screen(view{State: s, apps: someApps}, nil, noon, w, 24, false, pen{}), "\n"))
		if !strings.Contains(text, want+"\n") {
			t.Errorf("at %d columns, want %q in\n%s", w, want, text)
		}
	}
	partial := someApps
	partial.UnreadProcesses = 2
	if text := uncoded(strings.Join(screen(view{State: s, apps: partial}, nil, noon, 100, 24, false, pen{}), "\n")); !strings.Contains(text, "Chat 1.3 GB · others unread") {
		t.Errorf("top presents a partial list as whole:\n%s", text)
	}
}

func TestTopReadsAppsLessOftenThanItDraws(t *testing.T) {
	s := example(t, "crowded")
	s.Updated = time.Now()
	reads := 0
	d := dashboard{dir: himemDir(t, encode(t, s)), readApps: func([]mac.ID) (mac.Apps, error) {
		reads++
		return someApps, nil
	}}
	for second := range 11 {
		d.frame(s.Updated.Add(time.Duration(second)*time.Second), 100, 24)
	}
	if reads != 3 {
		t.Errorf("%d reads in 11 frames a second apart", reads)
	}
}
