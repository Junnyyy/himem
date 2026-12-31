package top

import (
	"slices"

	"github.com/Junnyyy/himem/internal/state"
)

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
