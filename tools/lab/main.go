// Command lab runs a real himem in a home folder of its own, so that an agent can try a change
// the way agents and people use himem. .claude/skills/verify says what to try.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Junnyyy/himem/internal/words"
)

const usage = `use one of these:
  go run ./tools/lab up NAME          builds himem, installs it in a new lab, and prints the path of the lab's own command, LAB
  LAB check                           says whether the lab is worth using
  LAB run AGENT 'COMMAND'             runs a command as claude, codex, opencode or person, and prints how it ended
  LAB start AGENT 'COMMAND'           does the same, but returns after 3 s and leaves the command running
  LAB wait RUN                        waits for the end of a run, by its number
  LAB top COLUMNSxROWS 'KEYS'         opens himem top, presses the keys, and prints the screen before and after each one
  LAB down                            uninstalls himem and removes the lab. The evidence stays`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "lab:", complaint(err))
		os.Exit(1)
	}
}

// complaint replaces the words that macOS has for a closed file, because Codex takes them for a
// sandbox denial and runs the command again.
func complaint(err error) string {
	return words.Denial.ReplaceAllString(err.Error(), "macOS refuses access")
}

func run(args []string) error {
	if len(args) == 2 && args[0] == "up" {
		return up(args[1])
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if len(args) == 3 && args[0] == detach {
		return leaveCaller(exe, args[1:])
	}
	if len(args) == 3 && args[0] == act {
		return actAs(args[1], args[2])
	}
	l, err := open(filepath.Dir(exe))
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "check":
		return l.check()
	case len(args) == 1 && args[0] == "down":
		return l.down()
	case len(args) == 2 && args[0] == "wait":
		return l.wait(args[1])
	case len(args) == 3 && args[0] == "run":
		r, err := l.start(args[1], args[2])
		if err != nil {
			return err
		}
		return r.finish()
	case len(args) == 3 && args[0] == "start":
		r, err := l.start(args[1], args[2])
		if err != nil {
			return err
		}
		return r.glance()
	case len(args) == 3 && args[0] == "top":
		return l.top(args[1], args[2])
	}
	return errors.New(usage)
}
