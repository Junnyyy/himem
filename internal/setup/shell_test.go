package setup

import (
	"os/exec"
	"strings"
	"testing"
)

func (m *mac) zsh(flag, script string, env ...string) string {
	m.t.Helper()
	cmd := exec.Command("/bin/zsh", flag, script)
	cmd.Env = append([]string{"HOME=" + m.Home, "PATH=" + m.Path, "TERM=dumb"}, env...)
	out, err := cmd.Output()
	if err != nil {
		m.t.Fatalf("zsh %s: %v", flag, err)
	}
	return strings.TrimSpace(string(out))
}

func TestShimsAreFoundByAgentsOnly(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		".codex/x": "", ".zshrc": "", ".zprofile": "",
		".zshenv": "setopt sh_word_split glob_subst extended_glob no_unset\nexport A=1",
	}
	m := newMac(t, files)
	const show = `print -r -- "$PATH"; whence -p xcodebuild`
	before := map[string]string{}
	for _, flag := range []string{"-c", "-lc", "-ic", "-lic"} {
		before[flag] = m.zsh(flag, show)
	}
	m.install()
	shim := m.at("bin", "xcodebuild")

	for flag, want := range before {
		if got := m.zsh(flag, show); got != want {
			t.Errorf("zsh %s without an agent changed:\n%s\nwas\n%s", flag, got, want)
		}
		for _, agent := range []string{"CODEX_THREAD_ID=1", "OPENCODE=1", "CURSOR_AGENT=1"} {
			got := m.zsh(flag, show, agent)
			if strings.Contains(flag, "i") {
				if got != want {
					t.Errorf("zsh %s with %s changed:\n%s\nwas\n%s", flag, agent, got, want)
				}
			} else if !strings.HasSuffix(got, "\n"+shim) || !strings.HasPrefix(got, m.at("bin")+":") {
				t.Errorf("zsh %s with %s gave\n%s", flag, agent, got)
			}
		}
	}

	// The person's terminal has himem itself, and an ordinary shell has not.
	if got := m.zsh("-ic", "himem --not-a-flag 2>&1; whence -w himem"); !strings.HasSuffix(got, "himem: function") {
		t.Errorf("a terminal has no himem command:\n%s", got)
	}

	// A terminal opened from an agent inherits its PATH.
	leaked := "PATH=" + m.at("bin") + ":" + m.Path
	if got := m.zsh("-ic", show, leaked, "CODEX_THREAD_ID=1"); got != before["-ic"] {
		t.Errorf("a terminal kept the agent's PATH:\n%s", got)
	}
	// Claude Code sets PATH itself, and a zsh script inside it must keep that.
	if got := m.zsh("-c", show, leaked, "CLAUDECODE=1"); !strings.HasSuffix(got, "\n"+shim) {
		t.Errorf("a script in Claude Code lost the shims:\n%s", got)
	}
}
