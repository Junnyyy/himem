// Command himem schedules the heavy commands that coding agents run on one Mac.
package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/daemon"
	"github.com/Junnyyy/himem/internal/setup"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top"
)

var label = "dev.himem"

const help = `himem queues the heavy commands of coding agents, and starts each one when this Mac has memory for it.
Commands such as "cargo test" go through it by themselves. There is nothing to call first.

  himem status         what runs, what waits and why, and what ended lately
  himem status --json  the same as JSON. When "current" is false, the lists are old and can hold commands that have ended
  himem top            a live screen of what runs, what waits, and what has the memory
  himem doctor         checks the installation and says how to repair it
  himem report         prints what to send to the authors of himem when something seems wrong. It sends nothing
  himem install        sets himem up for Claude Code, Codex, and OpenCode
  himem uninstall      puts every file back
  himem version        the version of this himem

  HIMEM=off cargo test  runs one command without the queue
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "himem:", err)
		os.Exit(1)
	}
}

// named puts the path of this himem into the commands that it tells a person to run, unless the
// shell finds it by name. A person's terminal does not have himem in its path.
type named struct{ exe, home string }

func (n named) in(text string) string {
	if found, err := exec.LookPath("himem"); err == nil {
		if real, err := filepath.EvalSymlinks(found); err == nil && real == n.exe {
			return text
		}
	}
	path := n.exe
	if rest, ok := strings.CutPrefix(path, n.home+"/"); ok {
		path = "~/" + rest
	}
	path = regexp.MustCompile(`[^\w@%+=:,./~-]`).ReplaceAllString(path, `\$0`)
	return strings.ReplaceAll(text, "`himem ", "`"+path+" ")
}

func (n named) Write(b []byte) (int, error) {
	_, err := os.Stdout.WriteString(n.in(string(b)))
	return len(b), err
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
	me := named{exe, home}
	c := setup.Config{
		Home: home, Binary: exe, Label: label, Tools: caller.Tools(), Path: os.Getenv("PATH"), Out: me,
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
		err = c.Install()
	case "version", "--version":
		fmt.Println(state.Build())
		return nil
	case "uninstall":
		err = c.Uninstall()
	case "doctor":
		err = c.Doctor()
	case "status":
		return top.Status(os.Stdout, root, asJSON)
	case "top":
		return top.Run(root)
	case "report":
		var checks strings.Builder
		c.Out = &checks
		if err := c.Doctor(); err != nil {
			fmt.Fprintln(&checks, err)
		}
		return top.Report(os.Stdout, top.ThisMac(), filepath.Join(home, ".himem"), home, me.in(checks.String()))
	default:
		return fmt.Errorf("unknown command %q. Run himem help", args[0])
	}
	if err != nil {
		return errors.New(me.in(err.Error()))
	}
	return nil
}
