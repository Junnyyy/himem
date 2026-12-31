package top

import (
	"fmt"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/state"
)

const (
	sideBySide = 150 // from here, the Mac and the commands each have a side of the screen
	between    = 4
	// From these heights, a blank line goes above each section. A narrow window needs more lines
	// for the same facts.
	airy, airyNarrow = 18, 24
)

// screen draws exactly h lines of fewer than w columns.
func screen(s view, past trend, fault error, now time.Time, w, h int, k pen) []string {
	w -= 2 // a margin on each side
	var body []string
	switch {
	case fault != nil && ordinary(fault):
		body = message("○ No figures yet", fault.Error(), w, k)
	case fault != nil:
		body = message(k.wrong("▲ No figures"), fault.Error(), w, k)
	case s.State.Stale(now):
		body = asleep(s, now, w, h, k)
	default:
		body = live(s.State, past, now, w, h, k)
	}
	lines := make([]string, h)
	for i := range min(h, len(body)) {
		if text := cut(strings.TrimRight(body[i], " "), w); text != "" {
			lines[i] = " " + text
		}
	}
	return lines
}

func message(verdict, text string, w int, k pen) []string {
	return append(append(header(k.bold(verdict), "", w, k), ""), wrap(text, min(w, 76))...)
}

// header puts the verdict and the counts on one line, or on two when they do not fit.
func header(verdict, counts string, w int, k pen) []string {
	lines := []string{verdict}
	switch one := verdict + "   " + counts; {
	case counts == "":
	case width(one) <= w:
		lines = []string{one}
	default:
		lines = append(lines, counts)
	}
	for _, aside := range []string{k.dim("himem   q quit"), k.dim("q quit")} {
		if with := ends(lines[0], aside, w); with != lines[0] {
			lines[0] = with
			break
		}
	}
	return lines
}

func live(s state.State, past trend, now time.Time, w, h int, k pen) []string {
	waiting, running := split(s.Jobs)
	lines := header(verdict(s, k), counts(s, running, waiting, now, w, k), w, k)
	gap := 0
	if h >= airyNarrow || h >= airy && ledgerOf(w).cores > 0 {
		gap = 1
		lines = append(lines, "")
	}
	h -= len(lines)

	commands := func(w int) []section {
		ended := finishedTable(s.Recent, now, k).past(w, k)
		if len(s.Jobs) == 0 {
			nothing := wrap("Nothing is running or waiting. Heavy commands of agents appear here.", min(w, 76))
			return []section{{from(runsAndWaits, len(nothing)), 1, func(int) []string { return nothing }}, ended}
		}
		return []section{runningTable(s, running, now, k).now(w, k), waitingTable(s, waiting, now, k).now(w, k), ended}
	}
	if w < sideBySide {
		all := append([]section{holdings(s, waiting, w, gap, k)}, commands(w)...)
		return append(lines, stack(h, gap, append(all, earlier(s, past, w, k)))...)
	}
	mac := w * 2 / 5
	return append(lines, beside(
		stack(h, gap, []section{holdings(s, waiting, mac, gap, k), earlier(s, past, mac, k)}),
		stack(h, gap, commands(w-mac-between)), mac)...)
}

// short is "Claude" for "Claude Code".
func short(agent string) string {
	agent, _, _ = strings.Cut(agent, " ")
	return agent
}

func (k pen) folder(path string) string { return place{home: k.home}.name(path) }

func counts(s state.State, running, waiting []state.Job, now time.Time, w int, k pen) string {
	slowed := 0
	for _, j := range running {
		if j.Slowed {
			slowed++
		}
	}
	text := fmt.Sprintf("%d running, %d waiting", len(running), len(waiting))
	if slowed > 0 {
		aside := fmt.Sprintf("%d slowed", slowed)
		if long := aside + " by other work"; width(text+", "+long) <= w {
			aside = long
		}
		text += ", " + k.held(aside)
	}
	if age := since(now, s.Updated); age > holds {
		text += ", last looked " + span(age) + " ago"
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
		return k.held("▲ Running commands may need " + gb(over) + " GB more than is free")
	}
	// Neither of these stops a start. A fanless Mac is hot under any long load.
	switch hot, tight := s.Thermal == mac.ThermalHeavy, s.Pressure >= mac.PressureWarning; {
	case hot && tight:
		return k.held("●") + k.bold(" The Mac is fine, if hot and tight on memory")
	case hot:
		return k.held("●") + k.bold(" The Mac is fine, if hot and slower")
	case tight:
		return k.held("●") + k.bold(" The Mac is fine, if tight on memory")
	}
	return k.well("●") + k.bold(" The Mac is fine")
}

func asleep(s view, now time.Time, w, h int, k pen) []string {
	last := coarse(since(now, s.Updated)) + " ago"
	var lines []string
	if len(s.Jobs)+s.ended == 0 {
		lines = message("○ Idle", "himem last looked "+last+". It starts by itself with the next heavy command of an agent. The memory and processor figures return then.", w, k)
	} else {
		lines = message("○ No current figures", "himem last looked "+last+". These commands had not finished then:", w, k)
		for _, j := range s.Jobs {
			was := "was running"
			if j.Waiting() {
				was = "was waiting"
			}
			lines = append(lines, "  "+was+"  "+j.Command+"  "+k.dim(short(j.Agent)+"  "+k.folder(j.Folder)))
		}
		if s.ended > 0 {
			lines = append(lines, wrap(endedSince(s.ended), min(w, 76))...)
		}
	}
	lines = append(lines, "")
	return append(lines, finishedTable(s.Recent, now, k).draw(h-len(lines), w, k)...)
}
