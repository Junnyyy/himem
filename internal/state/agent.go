package state

// Agents are the programs that himem tells apart, each by a variable that it sets for its
// commands. The first one found counts, because one agent can start another.
var Agents = []struct{ Variable, Name string }{
	{"CODEX_THREAD_ID", "Codex"},
	{"CLAUDECODE", "Claude Code"},
	{"OPENCODE", "OpenCode"},
	{"CURSOR_AGENT", "Cursor"},
}

const NoAgent = "Shell"

func AgentOf(env map[string]string) string {
	for _, a := range Agents {
		if env[a.Variable] != "" {
			return a.Name
		}
	}
	return NoAgent
}
