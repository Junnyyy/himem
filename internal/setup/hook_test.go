package setup

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func (m *mac) hook(event, input, envFile string) string {
	m.t.Helper()
	var out bytes.Buffer
	m.ClaudeHook(event, strings.NewReader(input), &out, envFile)
	if out.Len() == 0 {
		return ""
	}
	var answer hookOutput
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
		m.t.Fatalf("%v in %s", err, &out)
	}
	if answer.Specific.Context != sessionText {
		m.t.Errorf("context is %q", answer.Specific.Context)
	}
	return answer.Specific.Event
}

func TestSessionStartPutsShimsOnPath(t *testing.T) {
	m := newMac(t, map[string]string{".claude/x": ""})
	m.install()
	for _, before := range []string{"", "export B=2\n", "export B=2"} {
		env := filepath.Join(t.TempDir(), "env.sh")
		if before != "" {
			m.write(env, before, 0o644)
		}
		for _, source := range []string{"startup", "resume", "clear", "fork", "compact"} {
			if got := m.hook("session-start", `{"source":"`+source+`"}`, env); got != "SessionStart" {
				t.Errorf("%s: event %q", source, got)
			}
		}
		data, err := os.ReadFile(env)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(data), "export PATH="); n != 1 {
			t.Errorf("%d PATH lines in %q", n, data)
		}
		for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
			cmd := exec.Command(shell, "-c", string(data)+"command -v cargo; echo $B")
			cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + m.Path}
			out, err := cmd.Output()
			want := m.at("bin", "cargo") + "\n"
			if before != "" {
				want += "2"
			}
			if err != nil || strings.TrimSpace(string(out)) != strings.TrimSpace(want) {
				t.Errorf("%s found %q, %v; want %q", shell, out, err, want)
			}
		}
	}
}

func TestHookSaysNothingWithoutShims(t *testing.T) {
	m := newMac(t, nil)
	dir := filepath.Join(m.ClaudeDir, "session-env", "s1")
	env := filepath.Join(dir, "sessionstart-hook-0.sh")
	m.write(filepath.Join(dir, "other.sh"), "export A=1\n", 0o644)

	// himem was installed after the session began.
	if got := m.hook("session-start", `{"source":"compact"}`, env); got != "" {
		t.Errorf("compact spoke: %q", got)
	}
	if _, err := os.Stat(env); err == nil {
		t.Error("compact wrote a PATH that has no effect, so the next one would speak")
	}
	if got := m.hook("subagent-start", `{"session_id":"s1"}`, ""); got != "" {
		t.Errorf("subagent spoke: %q", got)
	}
	for name, envFile := range map[string]string{"none": "", "in a missing folder": m.Home + "/no/env.sh", "a folder": m.Home} {
		if got := m.hook("session-start", `{"source":"startup"}`, envFile); got != "" {
			t.Errorf("env file %s: spoke: %q", name, got)
		}
	}

	if got := m.hook("session-start", `{"source":"clear"}`, env); got != "SessionStart" {
		t.Errorf("after /clear: %q", got)
	}
	if got := m.hook("subagent-start", `{"session_id":"s1"}`, ""); got != "SubagentStart" {
		t.Errorf("subagent after /clear: %q", got)
	}
	if got := m.hook("subagent-start", `{"session_id":"unknown"}`, ""); got != "SubagentStart" {
		t.Errorf("subagent of a session without a folder: %q", got)
	}
}

func TestHookCommandNeverBlocks(t *testing.T) {
	m := newMac(t, map[string]string{".claude/x": ""})
	var settings struct {
		Hooks map[string][]hookGroup
	}
	m.install()
	if err := json.Unmarshal([]byte(m.read(".claude/settings.json")), &settings); err != nil {
		t.Fatal(err)
	}
	run := func(command string) (string, error) {
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = []string{"HOME=" + m.Home, "PATH=/usr/bin:/bin"}
		out, err := cmd.Output()
		return string(out), err
	}
	for event, arg := range map[string]string{"SessionStart": "session-start", "SubagentStart": "subagent-start"} {
		command := settings.Hooks[event][0].Hooks[0].Command
		m.write(m.at("bin", "himem"), "#!/bin/sh\necho \"$@\"\n", 0o755)
		if out, err := run(command); err != nil || out != "hook claude "+arg+"\n" {
			t.Errorf("%s ran %q, %v", event, out, err)
		}
		m.write(m.at("bin", "himem"), "#!/bin/sh\nexit 2\n", 0o755) // as a Go panic does
		if _, err := run(command); err != nil {
			t.Errorf("%s after a crash: %v", event, err)
		}
		if err := os.Remove(m.at("bin", "himem")); err != nil {
			t.Fatal(err)
		}
		if _, err := run(command); err != nil {
			t.Errorf("%s without himem: %v", event, err)
		}
	}
	for _, input := range []string{"", "null", "[1]", `{"source":7}`} {
		m.hook("session-start", input, "")
		m.hook("unknown", input, "")
	}
}

// Codex takes a failed command whose output holds one of these for a blocked one.
func TestTextNeverLooksLikeADenial(t *testing.T) {
	text := strings.ToLower(codexMark.text)
	for _, phrase := range []string{
		"sandbox", "permission denied", "operation not permitted", "read-only file system",
		"failed to write file", "seccomp", "landlock",
	} {
		if strings.Contains(text, phrase) {
			t.Errorf("the session text holds %q", phrase)
		}
	}
	if n := len(strings.Fields(sessionText)); n > 135 {
		t.Errorf("the session text has %d words, and every session pays for them", n)
	}
}
