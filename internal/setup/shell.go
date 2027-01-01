package setup

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
)

const zshLine = `if [[ -r ~/.himem/path.zsh ]]; then source ~/.himem/path.zsh; fi # himem`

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

// zsh -n accepts a trailing &&. Inspect how zsh parses the next line
// inside a function without executing the user's startup file.
func standsAlone(above string) error {
	const line = "himem-line"
	cmd := exec.Command("/bin/zsh", "-f", "-c", `functions[f]=$(</dev/stdin) && print -r -- "$functions[f]"`)
	cmd.Stdin = strings.NewReader(above + line)
	out, err := cmd.Output()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return err
	}
	if err != nil || !strings.HasSuffix("\n"+string(out), "\n\t"+line+"\n") {
		return leave{"zsh would read the himem line as part of the command above it", "Complete that command"}
	}
	return nil
}

// Login shells run path_helper after .zshenv. It puts system directories
// first, so .zlogin must restore the shim path.
func (c Config) zshFiles() []target {
	files := []target{{filepath.Join(c.ZshDir, ".zshenv"), "zsh"}, {filepath.Join(c.ZshDir, ".zlogin"), "zsh"}}
	// Often ~/.zshenv is what sets ZDOTDIR. An agent started from the Dock reads that one.
	if main := filepath.Join(c.Home, ".zshenv"); exists(main) && c.ZshDir != c.Home {
		files = append([]target{{main, "zsh"}}, files...)
	}
	return files
}

type agent struct{ name, env string }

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

func (c Config) envLine() string {
	return "export PATH=" + quote(c.at("bin")) + `:"$PATH"`
}

func quote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
