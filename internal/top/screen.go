package top

import (
	"fmt"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/state"
)

const (
	margin         = 1
	widest         = 100
	blankLinesFrom = 14
	listsFrom      = 7
	timeWidth      = 7

	screenKeys = "? help   q quit"
	helpKeys   = "? back   q quit"
)

// screen draws exactly h lines of fewer than w columns.
func screen(s view, fault error, now time.Time, w, h int, helping bool, k pen) []string {
	w = min(w-2*margin, widest)
	var body []string
	switch {
	case helping:
		body = help(w, h, k)
	case fault != nil && ordinary(fault):
		body = message("○ No figures yet", fault.Error(), w, k)
	case fault != nil:
		body = message(k.wrong("▲ No figures"), fault.Error(), w, k)
	case s.State.Stale(now):
		body = asleep(s, now, w, k)
	default:
		body = live(s.State, now, w, h, k)
	}
	lines := make([]string, h)
	for i := range min(h, len(body)) {
		if text := cut(strings.TrimRight(body[i], " "), w); text != "" {
			lines[i] = strings.Repeat(" ", margin) + text
		}
	}
	return lines
}

func header(title, keys string, w int, k pen) string {
	if with := ends(title, k.dim(keys), w); with != title {
		return with
	}
	return ends(title, k.dim("? help"), w)
}

func message(verdict, text string, w int, k pen) []string {
	return append([]string{header(k.bold(verdict), screenKeys, w, k), ""}, wrap(text, min(w, 76))...)
}

func live(s state.State, now time.Time, w, h int, k pen) []string {
	waiting, running := split(s.Jobs)
	lines := []string{header(verdict(s, k), screenKeys, w, k)}
	if h < listsFrom {
		return append(append(lines, fmt.Sprintf("%d running, %d waiting", len(running), len(waiting))), memoryBar(s, w, k)...)
	}
	var gap []string
	if h >= blankLinesFrom {
		gap = []string{""}
	}
	lines = append(append(append(lines, gap...), memoryBar(s, w, k)...), gap...)
	if len(s.Jobs) == 0 {
		return append(lines, wrap(quiet(s, now), min(w, 76))...)
	}
	runs, waits := runningList(running, s.Updated, now, w, k), waitingList(waiting, s.Updated, now, w, k)
	if len(running) == 0 || len(waiting) == 0 {
		gap = nil
	}
	spare := h - len(lines) - len(gap)
	forRuns := max(spare-waits.height(), min(runs.height(), spare/2))
	lines = append(append(lines, runs.draw(forRuns, w, k)...), gap...)
	return append(lines, waits.draw(h-len(lines), w, k)...)
}

func quiet(s state.State, now time.Time) string {
	text := "Nothing is running or waiting. Heavy commands of agents appear here."
	if len(s.Recent) > 0 {
		text += " The last one, " + s.Recent[0].Command + ", ended " + coarse(since(now, s.Recent[0].Ended)) + " ago."
	}
	return text
}

func verdict(s state.State, k pen) string {
	switch over := expected(s) - s.Machine.Free; {
	case s.Machine.MemoryShort && s.Machine.Hot:
		return k.wrong("▲ Memory is short and the Mac is too hot")
	case s.Machine.MemoryShort:
		return k.wrong("▲ Memory is short")
	case s.Machine.Hot:
		return k.wrong("▲ The Mac is too hot")
	case over > 0:
		return k.caution("▲ Running commands may need " + gb(over) + " GB more than is free")
	}
	// Neither of these stops a start. A fanless Mac is hot under any long load.
	switch hot, tight := s.Thermal == mac.ThermalHeavy, s.Pressure >= mac.PressureWarning; {
	case hot && tight:
		return k.caution("●") + k.bold(" The Mac is fine, if hot and tight on memory")
	case hot:
		return k.caution("●") + k.bold(" The Mac is fine, if hot and slower")
	case tight:
		return k.caution("●") + k.bold(" The Mac is fine, if tight on memory")
	}
	return k.well("●") + k.bold(" The Mac is fine")
}

func asleep(s view, now time.Time, w int, k pen) []string {
	last := coarse(since(now, s.Updated)) + " ago"
	if len(s.Jobs)+s.ended == 0 {
		return message("○ Idle", "himem last looked "+last+". It starts by itself with the next heavy command of an agent.", w, k)
	}
	lines := message("○ No current figures", "himem last looked "+last+". These commands had not finished then:", w, k)
	for _, j := range s.Jobs {
		was := "was running"
		if j.Waiting() {
			was = "was waiting"
		}
		lines = append(lines, "  "+was+"  "+j.Command+"  "+k.dim(k.folder(j.Folder)))
	}
	if s.ended > 0 {
		lines = append(lines, wrap(endedSince(s.ended), min(w, 76))...)
	}
	return lines
}
