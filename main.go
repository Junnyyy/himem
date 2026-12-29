// Command himem schedules the heavy commands that coding agents run on one Mac.
package main

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/daemon"
	"github.com/Junnyyy/himem/internal/setup"
)

var label = "dev.himem"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "himem:", err)
		os.Exit(1)
	}
}

func run() error {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	root := filepath.Dir(filepath.Dir(exe))
	if caller.IsTool(filepath.Base(os.Args[0])) {
		os.Exit(caller.Shim(exe, root, label, daemon.Notices(os.Args)))
	}
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("himem schedules heavy agent commands when the Mac has room.\nUsage: himem install | uninstall | doctor | daemon")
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
	if len(args) != 1 {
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
	// status and top read root + "/state.json".
	default:
		return fmt.Errorf("unknown command %q. Run himem help", args[0])
	}
}
