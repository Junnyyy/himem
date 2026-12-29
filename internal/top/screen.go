package top

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

// A pen writes for one person's terminal. The ANSI colours follow their own theme and work in
// Terminal.app. There are two: cyan for what agents hold, red for a Mac in trouble. Every state
// also has a word or a shape.
type pen struct {
	colour   bool
	home     string
	sessions sessions
}

// sessions gives each agent session a letter: that of its index. The queue takes turns between
// sessions, so the person needs to see which commands belong together.
type sessions [26]string

// meet returns the letters once the sessions of jobs have theirs. A session keeps its letter
// while it has no command, because an agent pauses between two of them. With no letter unused,
// a new session takes that of one without a command.
func (all sessions) meet(jobs []state.Job) sessions {
	active := map[string]bool{"": true}
	for _, j := range jobs {
		active[j.Session] = true
	}
	for _, j := range jobs {
		if j.Session == "" || slices.Contains(all[:], j.Session) {
			continue
		}
		i := slices.Index(all[:], "")
		if i < 0 {
			i = slices.IndexFunc(all[:], func(name string) bool { return !active[name] })
		}
		if i >= 0 {
			all[i] = j.Session
		}
	}
	return all
}

// agent heads a column and names the agent of each job in it, with the letter of its session if
// jobs of more than one are on the screen.
func (k pen) agent(jobs []state.Job) (heading string, name func(state.Job) string) {
	first := ""
	for _, j := range jobs {
		if first == "" {
			first = j.Session
		}
		if j.Session != "" && j.Session != first {
			return "session", func(j state.Job) string {
				letter := " "
				if i := slices.Index(k.sessions[:], j.Session); i >= 0 && j.Session != "" {
					letter = string(rune('A' + i))
				}
				return letter + " " + short(j.Agent)
			}
		}
	}
	return "agent", func(j state.Job) string { return short(j.Agent) }
}

func (pen) bold(s string) string { return "\x1b[1m" + s + "\x1b[m" }
func (pen) dim(s string) string  { return "\x1b[2m" + s + "\x1b[m" }

func (k pen) agents(s string) string {
	if !k.colour {
		return s
	}
	return "\x1b[36m" + s + "\x1b[m"
}

func (k pen) trouble(s string) string {
	if !k.colour {
		return k.bold(s)
	}
	return "\x1b[1;31m" + s + "\x1b[m"
}

const widest = 142 // beyond this, a row is too long for the eye to follow

// screen draws exactly h lines of fewer than w columns.
func screen(s view, fault error, now time.Time, w, h int, k pen) []string {
	w = min(w, widest) - 2 // a margin on each side
	var body []string
	switch {
	case fault != nil && ordinary(fault):
		body = append([]string{k.title("○ No figures yet"), ""}, wrap(fault.Error(), min(w, 76))...)
	case fault != nil:
		body = append([]string{k.title(k.trouble("▲ No figures")), ""}, wrap(fault.Error(), min(w, 76))...)
	case stale(s.State, now):
		body = asleep(s, now, w, h-1, k)
	default:
		body = live(s.State, now, w, h-1, k)
	}
	if h > 1 {
		body = append(body, make([]string, h)...)[:h]
		body[h-1] = k.dim("q  quit")
	}
	lines := make([]string, h)
	for i := range min(h, len(body)) {
		if text := cut(body[i], w); text != "" {
			lines[i] = " " + text
		}
	}
	return lines
}

// short is "Claude" for "Claude Code".
func short(agent string) string {
	agent, _, _ = strings.Cut(agent, " ")
	return agent
}

func (k pen) folder(path string) string { return place{home: k.home}.name(path) }

func (k pen) title(headline string) string { return k.bold("himem") + "  " + headline }

func live(s state.State, now time.Time, w, h int, k pen) []string {
	gap := []string{""}
	if h < 18 {
		gap = nil
	}
	waiting, running := split(s.Jobs)
	lines := []string{ends(k.title(headline(s, k)), k.dim(fmt.Sprintf("%d running, %d waiting", len(running), len(waiting))), w)}
	if age := since(now, s.Updated); age > 35*time.Second { // one missed write
		lines[0] = ends(k.title(headline(s, k)), k.dim("last looked "+span(age)+" ago"), w)
	}
	lines = append(lines, gap...)
	lines = append(lines, memoryPicture(s, running, w, k)...)
	lines = append(lines, gap...)
	lines = append(lines, processor(s, running, w, k))
	if len(s.Jobs) == 0 {
		lines = append(append(lines, gap...), k.dim("Nothing is running or waiting. Heavy commands of agents appear here."))
	}

	run, wait := runningTable(s, running, now, k), waitingTable(s, waiting, now, k)
	room := h - len(lines)
	for _, t := range []table{run, wait} {
		if len(t.rows) > 0 {
			room -= len(gap)
		}
	}
	a, b := share(room, run.height(), wait.height())
	for _, part := range [][]string{run.draw(a, w, k), wait.draw(b, w, k)} {
		if part != nil {
			lines = append(append(lines, gap...), part...)
		}
	}
	return append(append(lines, gap...), finishedTable(s.Recent, now, k).draw(h-len(lines)-len(gap), w, k)...)
}

func headline(s state.State, k pen) string {
	switch over := expected(s) - s.Machine.Free; {
	case s.Machine.MemoryShort && s.Machine.Hot:
		return k.trouble("▲ Memory is short and the Mac is too hot")
	case s.Machine.MemoryShort:
		return k.trouble("▲ Memory is short")
	case s.Machine.Hot:
		return k.trouble("▲ The Mac is too hot")
	case over > 0:
		return k.bold("▲ Running commands may need " + gb(over) + " GB more than is free")
	}
	// Neither of these stops a start. A fanless Mac is hot under any long load.
	switch hot, tight := s.Thermal == mac.ThermalHeavy, s.Pressure >= mac.PressureWarning; {
	case hot && tight:
		return "● The Mac is fine, if hot and tight on memory"
	case hot:
		return "● The Mac is fine, if hot and slower"
	case tight:
		return "● The Mac is fine, if tight on memory"
	}
	return "● The Mac is fine"
}

// memoryPicture splits all memory in four. The daemon measures free memory and what jobs hold.
// The rest belongs to the person's apps and macOS.
func memoryPicture(s state.State, running []state.Job, w int, k pen) []string {
	var agents sched.Bytes
	for _, j := range running {
		agents += j.Footprint
	}
	free := min(max(0, s.Machine.Free), s.Machine.RAM)
	soon := expected(s)
	// Footprints count compressed memory at full size, so they can exceed what is in use. The
	// share of the apps is then not known.
	apps := s.Machine.RAM - free - agents
	parts := []struct {
		glyph, name string
		style       func(string) string
		size, part  sched.Bytes // measured, and its part of the bar
	}{
		{"▓", "apps and macOS", k.dim, apps, max(0, apps)},
		{"█", "agents now", k.agents, agents, min(agents, s.Machine.RAM-free)},
		{"▒", "agents soon", k.agents, soon, soon},
		{"·", "left", k.dim, max(0, free-soon), max(0, free-soon)},
	}
	if w < 76 {
		parts[0].name = "apps"
	}
	bar := ""
	var legend []string
	var sum sched.Bytes
	drawn := 0
	for _, p := range parts {
		sum = min(sum+p.part, s.Machine.RAM)
		end := int(math.Round(float64(sum) / float64(s.Machine.RAM) * float64(w)))
		if n := end - drawn; n > 0 {
			bar += p.style(strings.Repeat(p.glyph, n))
			drawn = end
		}
		size := gb(p.size)
		if p.size < 0 {
			size = "-"
		}
		legend = append(legend, p.style(p.glyph)+" "+p.name+" "+right(size, 4))
	}
	room := k.dim("room for new commands ") + gb(max(0, s.ForAgents)) + k.dim(" GB")
	lines := []string{ends(k.bold("Memory")+k.dim("  "+gb(s.Machine.RAM)+" GB"), room, w), bar}
	if all := strings.Join(legend, "   "); width(all) <= w {
		return append(lines, all)
	}
	return append(lines, left(legend[0], 14)+legend[1], left(legend[3], 14)+legend[2])
}

func processor(s state.State, running []state.Job, w int, k pen) string {
	used, held := 0.0, 0
	for _, j := range running {
		used += j.Cores
		if j.Slowed {
			held++
		}
	}
	size := s.Machine.CPUs // one column for each core, or two
	if w >= 90 {
		size *= 2
	}
	size = min(size, w/3)
	full := int(math.Round(min(1, max(0, used/float64(s.Machine.CPUs))) * float64(size)))
	bar := k.agents(strings.Repeat("█", full)) + k.dim(strings.Repeat("·", size-full))
	text, aside := fmt.Sprintf("%4.1f of %d cores", used, s.Machine.CPUs), ""
	if w >= 60 {
		text = "agents use " + text
	}
	if held > 0 {
		aside = k.bold(fmt.Sprintf("%d slowed by other work", held))
	}
	return ends(k.bold("Processor")+"  "+bar+"  "+text, aside, w)
}

func asleep(s view, now time.Time, w, h int, k pen) []string {
	last := coarse(since(now, s.Updated)) + " ago"
	lines := []string{k.title("○ Idle"), ""}
	if len(s.Jobs)+s.ended == 0 {
		lines = append(lines, wrap("himem last looked "+last+". It starts by itself with the next heavy command of an agent. The memory and processor figures return then.", min(w, 76))...)
	} else {
		lines[0] = k.title("○ No current figures")
		lines = append(lines, wrap("himem last looked "+last+". These commands had not finished then:", min(w, 76))...)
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
