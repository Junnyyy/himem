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

func (c Config) usesZshLine() bool {
	_, codex := c.find("codex")
	_, opencode := c.find("opencode")
	return codex || opencode || isDir(c.CodexDir)
}

// envLine is what Claude Code runs before each command. A path may hold spaces and quotes.
func (c Config) envLine() string {
	return "export PATH='" + strings.ReplaceAll(c.at("bin"), "'", `'\''`) + `':"$PATH"`
}
