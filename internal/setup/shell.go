package setup

import (
	"os/exec"
	"path/filepath"
	"strings"
)

const zshLine = `if [[ -r ~/.himem/path.zsh ]]; then source ~/.himem/path.zsh; fi # himem`

// CLAUDECODE is not in the list. Claude Code gets its PATH from the session hook, and its MCP
// servers and hooks would otherwise queue too.
const pathZsh = `# Written by himem. A command that a coding agent runs finds himem's shims first.
# An interactive shell never does, even one that an agent's variables leaked into. It only gets a
# himem command, for "himem top" and "himem doctor".
() {
  emulate -L zsh
  local shims=$HOME/.himem/bin
  if [[ -o interactive ]]; then
    path=("${(@)path:#$shims}")
    function himem { "$HOME/.himem/bin/himem" "$@" }
  elif [[ -n $CODEX_THREAD_ID$OPENCODE$CURSOR_AGENT ]]; then
    path=("$shims" "${(@)path:#$shims}")
    export PATH
  fi
}
`

// standsAlone returns a leave when zsh would read the line after this text as part of a command
// that the text began. zsh -n does not tell, because it accepts an && at the end. So zsh parses
// the text and one more line as the body of a function, which does not run, and prints how it
// read them.
func standsAlone(above string) error {
	const line = "himem-line"
	cmd := exec.Command("/bin/zsh", "-f", "-c", `functions[f]=$(</dev/stdin) && print -r -- "$functions[f]"`)
	cmd.Stdin = strings.NewReader(above + line)
	out, err := cmd.Output()
	if err != nil || !strings.HasSuffix("\n"+string(out), "\n\t"+line+"\n") {
		return leave{"zsh would read the himem line as part of the command above it", "Complete that command"}
	}
	return nil
}

// zshFiles are the files every agent shell reads. A login shell runs path_helper after .zshenv,
// which moves the system folders back to the front, so .zlogin repeats the line.
func (c Config) zshFiles() []target {
	files := []target{{filepath.Join(c.ZshDir, ".zshenv"), "zsh"}, {filepath.Join(c.ZshDir, ".zlogin"), "zsh"}}
	// Often ~/.zshenv is what sets ZDOTDIR. An agent started from the Dock reads that one.
	if main := filepath.Join(c.Home, ".zshenv"); exists(main) && c.ZshDir != c.Home {
		files = append([]target{{main, "zsh"}}, files...)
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
