package setup

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type hookInput struct {
	SessionID string `json:"session_id"`
	Source    string `json:"source"`
}

type hookOutput struct {
	Specific struct {
		Event   string `json:"hookEventName"`
		Context string `json:"additionalContext"`
	} `json:"hookSpecificOutput"`
}

// ClaudeHook answers `himem hook claude <event>`. envFile is $CLAUDE_ENV_FILE. It has no error to
// return, because a hook must never stand in the agent's way: the caller always exits 0.
func (c Config) ClaudeHook(event string, in io.Reader, out io.Writer, envFile string) {
	defer func() { _ = recover() }()
	var input hookInput
	_ = json.NewDecoder(in).Decode(&input)

	var answer hookOutput
	switch event {
	case "session-start":
		if !c.enterSession(input.Source, envFile) {
			return
		}
		answer.Specific.Event = "SessionStart"
	case "subagent-start":
		if c.sessionLacksShims(input.SessionID) {
			return
		}
		answer.Specific.Event = "SubagentStart"
	default:
		return
	}
	answer.Specific.Context = sessionText
	_ = json.NewEncoder(out).Encode(answer)
}

// enterSession reports whether the shims are on the PATH of the session's commands. Claude Code
// reads the env file once, at the start. If himem was installed after that, writing at a
// compaction has no effect, and the agent would hear about shims it does not have.
func (c Config) enterSession(source, envFile string) bool {
	if envFile == "" {
		return false
	}
	data, err := os.ReadFile(envFile)
	if err != nil && !os.IsNotExist(err) {
		return false
	}
	text, line := string(data), c.envLine()
	if findLines(text, line) >= 0 {
		return true
	}
	if source == "compact" {
		return false
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		line = "\n" + line
	}
	f, err := os.OpenFile(envFile, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return false
	}
	_, err = f.WriteString(line + "\n")
	return f.Close() == nil && err == nil
}

// sessionLacksShims is true only on evidence. A subagent hook gets no env file, so this looks in
// the folder where Claude Code 2.1 keeps them. If that folder moves, the agent gets the text.
func (c Config) sessionLacksShims(session string) bool {
	if session == "" || session != filepath.Base(session) {
		return false
	}
	dir := filepath.Join(c.ClaudeDir, "session-env", session)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if data, err := os.ReadFile(filepath.Join(dir, entry.Name())); err != nil || findLines(string(data), c.envLine()) >= 0 {
			return false
		}
	}
	return true
}
