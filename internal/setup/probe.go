package setup

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// probe is one way in which an agent starts a shell.
type probe struct {
	who     string
	env     string // what marks the shell as an agent's
	zdotdir string // empty when ZDOTDIR is not set
	flag    string
	prelude string // run before the question
	file    string // the startup file whose himem line must work
}

// zshProbes covers each installed agent. An agent started from the Dock does not get a ZDOTDIR
// that only a terminal sets.
func (c Config) zshProbes() []probe {
	var probes []probe
	for _, agent := range c.zshAgents() {
		login := filepath.Join(c.ZshDir, ".zlogin")
		add := func(note, zdotdir, env string) {
			probes = append(probes,
				probe{who: agent.name + " (zsh -c" + note + ")", env: agent.env, zdotdir: zdotdir, flag: "-c", file: env},
				probe{who: agent.name + " (zsh -lc" + note + ")", env: agent.env, zdotdir: zdotdir, flag: "-lc", file: login})
		}
		if c.ZshDir == c.Home {
			add("", "", filepath.Join(c.Home, ".zshenv"))
			continue
		}
		add("", c.ZshDir, filepath.Join(c.ZshDir, ".zshenv"))
		add(", without ZDOTDIR", "", filepath.Join(c.Home, ".zshenv"))
	}
	return probes
}

// ask has a real shell say where it finds each tool. Another folder may come before the shims, as
// Claude Code's own does, so only the answer counts and not the order of PATH.
func (c Config) ask(p probe, tools []string) (problem, cure string) {
	const say = `print; for tool; do print -r -- "himem-doctor:$tool:$(whence -p -- $tool)"; done`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/zsh", append([]string{"-o", "sourcetrace", p.flag, p.prelude + say, "zsh"}, tools...)...)
	path := slices.DeleteFunc(filepath.SplitList(c.Path), func(dir string) bool { return dir == c.at("bin") })
	cmd.Env = []string{"HOME=" + c.Home, "PATH=" + strings.Join(path, ":"), "TERM=dumb", p.env}
	if p.zdotdir != "" && p.zdotdir != c.Home {
		cmd.Env = append(cmd.Env, "ZDOTDIR="+p.zdotdir)
	}
	var out, trace bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &trace
	cmd.WaitDelay = time.Second
	_ = cmd.Run()

	found := map[string]string{}
	for line := range strings.Lines(out.String()) {
		if rest, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "himem-doctor:"); ok {
			tool, path, _ := strings.Cut(rest, ":")
			found[tool] = path
		}
	}
	var missed []string
	for _, tool := range tools {
		if path, ok := found[tool]; !ok {
			return "no answer from the shell for " + p.who, "Look in your zsh files for an `exit`, an `exec` or a command that waits"
		} else if path != c.at("bin", tool) {
			missed = append(missed, tool+" ("+path+")")
		}
	}
	if len(missed) == 0 {
		return "", ""
	}
	why, cure := c.explain(p, sourced(trace.String()))
	return p.who + " misses the shim for " + strings.Join(missed, ", ") + why, cure
}

func (c Config) explain(p probe, read []string) (why, cure string) {
	if p.file == "" {
		return "", "Look for a line in ~/.zshenv that changes PATH"
	}
	name := c.short(p.file)
	at := slices.Index(read, p.file)
	switch {
	case at < 0 && c.ZshDir != c.Home && p.zdotdir == "":
		return ". zsh does not read " + name, "Add `export ZDOTDIR=" + quote(c.ZshDir) + "` to ~/.zshenv, then run `himem install`"
	case at < 0:
		return ". zsh does not read " + name, "If ~/.zshenv sets ZDOTDIR, export it there and run `himem install` in a new terminal. If not, look in your zsh files for `unsetopt RCS`, which makes zsh skip the later ones, and remove it"
	case !slices.Contains(read[at:], c.at("path.zsh")):
		return ". The himem line is in " + name + ", but zsh does not get to it",
			"Look above it for a `return`, or for a here-document (<<) that does not end, and move the line in front of that"
	}
	return "", "Make the himem line the last one in " + name
}

// sourced lists the files that zsh read, from the lines of its sourcetrace option:
// "+/Users/me/.zshenv:1> <sourcetrace>".
func sourced(trace string) (files []string) {
	for line := range strings.Lines(trace) {
		place, ok := strings.CutSuffix(strings.TrimSpace(line), "> <sourcetrace>")
		if i := strings.LastIndexByte(place, ':'); ok && i > 0 {
			files = append(files, filepath.Clean(strings.TrimPrefix(place[:i], "+")))
		}
	}
	return files
}
