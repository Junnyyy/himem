// Command himem schedules the heavy commands that coding agents run on one Mac.
package main

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/daemon"
	"github.com/Junnyyy/himem/internal/setup"
	"github.com/Junnyyy/himem/internal/top"
)

var label = "dev.himem"

const help = `himem queues the heavy commands of coding agents, and starts each one when this Mac has memory for it.
Commands such as "cargo test" go through it by themselves. There is nothing to call first.

  himem status         what runs, what waits and why, and what ended lately
  himem status --json  the same as JSON. When "current" is false, the lists are old and can hold commands that have ended
  himem top            the same as a live screen
  himem doctor         checks the installation and says how to repair it
  himem install        sets himem up for Claude Code, Codex, and OpenCode
  himem uninstall      puts every file back

  HIMEM=off cargo test  runs one command without the queue
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "himem:", err)
		os.Exit(1)
	}
}

func run() error {
	exe, err := os.Executable()
	name := caller.Name(exe) // of the link, which argv[0] need not tell
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	root := filepath.Dir(filepath.Dir(exe))
	if caller.IsTool(name) {
		os.Exit(caller.Shim(exe, name, root, label, daemon.Notices(append([]string{name}, os.Args[1:]...))))
	}
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Print(help)
		return nil
	}
	home, _ := os.UserHomeDir()
	if filepath.Base(root) == ".himem" {
		home = filepath.Dir(root)
	}
	c := setup.Config{
		Home: home, Binary: exe, Label: label, Tools: caller.Tools(), Path: os.Getenv("PATH"), Out: os.Stdout,
		ClaudeDir: cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude")),
		CodexDir:  cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(home, ".codex")),
		ZshDir:    cmp.Or(os.Getenv("ZDOTDIR"), home),
		Launchctl: func(args ...string) (string, error) {
			out, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
			return string(out), err
		},
	}
	if args[0] == "hook" {
		signal.Ignore(syscall.SIGPIPE)
		if len(args) == 3 && args[1] == "claude" {
			c.ClaudeHook(args[2], os.Stdin, os.Stdout, os.Getenv("CLAUDE_ENV_FILE"))
		}
		return nil
	}
	if err != nil {
		return err
	}
	asJSON := slices.Equal(args, []string{"status", "--json"})
	if len(args) != 1 && !asJSON {
		return fmt.Errorf("expected one command. Run himem help")
	}
	switch args[0] {
	case "daemon":
		return daemon.Run(root, 5*time.Minute)
	case "install":
		return c.Install()
	case "uninstall":
		return c.Uninstall()
	case "doctor":
		return c.Doctor()
	case "status":
		return top.Status(os.Stdout, root, asJSON)
	case "top":
		return top.Run(root)
	default:
		return fmt.Errorf("unknown command %q. Run himem help", args[0])
	}
}
