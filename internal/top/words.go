package top

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

const itsTurn = "its turn"

// waitsFor completes "waits for" in the dashboard.
var waitsFor = map[sched.Reason]string{
	sched.NeedsMemory: "agents",
	sched.NeedsApps:   "apps",
	sched.NeedsMac:    "an idle Mac",
	sched.NeedsCores:  "cores",
	sched.TooHot:      "cooling",
	sched.MemoryShort: "memory",
	sched.Behind:      itsTurn,
	sched.NotItsTurn:  itsTurn,
}

// since counts whole seconds on the clock's own grid, so that every duration on a screen ticks
// at the same moment and none skips a second. A clock set back gives zero.
func since(now, then time.Time) time.Duration {
	return max(0, now.Truncate(time.Second).Sub(then.Truncate(time.Second)))
}

// span is at most six columns wide below 100 days.
func span(d time.Duration) string {
	s := int(d / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	case s < 86400:
		return fmt.Sprintf("%dh%02dm", s/3600, s/60%60)
	}
	return fmt.Sprintf("%dd%02dh", s/86400, s/3600%24)
}

// coarse is for the past, where the largest unit is enough.
func coarse(d time.Duration) string {
	s := int(d / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	case s < 86400:
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dd", s/86400)
}

// startsIn is the time left until the predicted start, rounded because it is a prediction.
// It is zero when that time has passed.
func startsIn(j state.Job, updated, now time.Time) time.Duration {
	left := j.Decision.Wait - since(now, updated)
	step := 5 * time.Second
	if left > 10*time.Minute {
		step = time.Minute
	}
	return max(0, (left + step - 1).Truncate(step))
}

// gb counts as macOS does, where 16 GB of memory is 16 GiB.
func gb(b sched.Bytes) string {
	if b > 0 && b < sched.GiB/20 {
		return "<0.1"
	}
	return fmt.Sprintf("%.1f", float64(b)/float64(sched.GiB))
}

// apart writes two amounts so that a reader sees which is larger.
func apart(a, b sched.Bytes) (string, string) {
	if x, y := gb(a), gb(b); x != y || a == b {
		return x + " GB", y + " GB"
	}
	return fmt.Sprintf("%d MB", a/sched.MiB), fmt.Sprintf("%d MB", b/sched.MiB)
}

// place is where the reader is, so that paths can be told from there.
type place struct{ home, dir string }

// name is safe to show.
func (p place) name(folder string) string { return words.Name(p.relative(folder)) }

func (p place) relative(folder string) string {
	if folder == p.dir && folder != "" {
		return "this folder"
	}
	for _, base := range []struct{ path, as string }{{p.dir, "."}, {p.home, "~"}} {
		if rest, ok := strings.CutPrefix(folder, strings.TrimSuffix(base.path, "/")+"/"); ok && base.path != "" && base.path != "/" {
			return base.as + "/" + rest
		}
	}
	if folder == p.home && folder != "" {
		return "~"
	}
	return folder
}

// here reports whether the reader's own commands run in folder.
func (p place) here(folder string) bool {
	rest, err := filepath.Rel(p.dir, folder)
	return p.dir != "" && err == nil && rest != ".." && !strings.HasPrefix(rest, "../")
}
