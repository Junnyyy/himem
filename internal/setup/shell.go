package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const zshLine = `if [[ -r ~/.himem/path.zsh ]]; then source ~/.himem/path.zsh; fi # himem`

// CLAUDECODE is not in the list. Claude Code gets its PATH from the session hook, and its MCP
// servers and hooks would otherwise queue too.
const pathZsh = `# Written by himem. A command that a coding agent runs finds himem's shims first.
# An interactive shell never does, even one that an agent's variables leaked into.
() {
  emulate -L zsh
  local shims=$HOME/.himem/bin
  if [[ -o interactive ]]; then
    path=("${(@)path:#$shims}")
  elif [[ -n $CODEX_THREAD_ID$OPENCODE$CURSOR_AGENT ]]; then
    path=("$shims" "${(@)path:#$shims}")
    export PATH
  fi
}
`

var zshMark = block{text: zshLine, sign: ".himem/path.zsh", valid: zshParses}

func zshParses(text string) error {
	cmd := exec.Command("/bin/zsh", "-f", "-n", "/dev/stdin")
	cmd.Stdin = strings.NewReader(text)
	if cmd.Run() != nil {
		return leave("zsh cannot parse it with a line added at the end")
	}
	return nil
}

// zshFiles are the files every agent shell reads. A login shell runs path_helper after .zshenv,
// which moves the system folders back to the front, so .zlogin repeats the line.
func (c Config) zshFiles() []string {
	files := []string{filepath.Join(c.ZshDir, ".zshenv"), filepath.Join(c.ZshDir, ".zlogin")}
	// Often ~/.zshenv is what sets ZDOTDIR. An agent started from the Dock reads that one.
	main := filepath.Join(c.Home, ".zshenv")
	if _, err := os.Lstat(main); err == nil && main != files[0] {
		files = append([]string{main}, files...)
	}
	return files
}

type agent struct{ name, env string }

// zshAgents are the installed agents that depend on the zsh files.
func (c Config) zshAgents() []agent {
	var agents []agent
	if _, ok := c.find("codex"); ok || isDir(c.CodexDir) {
		agents = append(agents, agent{"a Codex command", "CODEX_THREAD_ID=himem"})
	}
	if _, ok := c.find("opencode"); ok {
		agents = append(agents, agent{"an OpenCode command", "OPENCODE=1"})
	}
	return agents
}

// envLine is what Claude Code runs before each command.
func (c Config) envLine() string {
	return "export PATH=" + quote(c.at("bin")) + `:"$PATH"`
}

// quote makes one shell word of a path, which may hold spaces and quotes.
func quote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
