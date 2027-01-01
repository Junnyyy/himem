package top

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

const (
	namedApps = 3
	appsEvery = 5 * time.Second // one reading takes about 10 ms, and apps grow slowly
)

// Quitting an app can help a command that apps or a short Mac hold back, and no other.
func appsHoldBack(jobs []state.Job) bool {
	return slices.ContainsFunc(jobs, func(j state.Job) bool {
		r := j.Decision.Reason
		return j.Waiting() && !j.Decision.Start && (r == sched.NeedsApps || r == sched.MemoryShort)
	})
}

// appsBesides reads the apps without what himem's own commands hold, which is shown already. A
// reading that fails, as it does in a sandbox, leaves the apps out.
func appsBesides(jobs []state.Job, read func([]mac.ID) (mac.Apps, error)) mac.Apps {
	ids := make([]mac.ID, len(jobs))
	for i, j := range jobs {
		ids[i] = mac.ID{PID: j.PID, Start: j.ProcessStart}
	}
	apps, err := read(ids)
	if err != nil {
		return mac.Apps{}
	}
	return apps
}

func appFigures(apps mac.Apps) []string {
	var figures []string
	for _, a := range apps.Largest[:min(namedApps, len(apps.Largest))] {
		figures = append(figures, cut(words.Name(a.Name), 24)+" "+gb(a.Footprint)+" GB")
	}
	return figures
}

// appsText is for `himem status`, which agents read too, so it says who may act on it.
func appsText(apps mac.Apps) string {
	figures := appFigures(apps)
	if len(figures) == 0 {
		return ""
	}
	text := "Your apps using the most memory now: " + strings.Join(figures, ", ") + "."
	if apps.Unread > 0 {
		text += fmt.Sprintf(" %d of your processes could not be read, so others may hold more.", apps.Unread)
	}
	return text + " Only the person at this Mac should quit an app."
}

func appsLine(apps mac.Apps, w int, k pen) []string {
	figures := appFigures(apps)
	if len(figures) == 0 {
		return nil
	}
	indent := left("", timeWidth+2)
	text := ""
	for _, form := range []struct {
		label string
		n     int
	}{{"largest apps", 3}, {"largest apps", 2}, {"apps", 2}, {"apps", 1}} {
		text = k.dim(form.label) + "  " + strings.Join(figures[:min(form.n, len(figures))], k.dim(" · "))
		if apps.Unread > 0 {
			text += k.dim(" · ") + "others unread"
		}
		if width(indent+text) <= w {
			break
		}
	}
	return []string{indent + text}
}
