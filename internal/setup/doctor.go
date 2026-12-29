package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	reinstall = "Run `himem install`"
	moveAway  = "Move it away, then run `himem uninstall` and `himem install`"
)

type checkup struct {
	Config
	rec    *record
	failed int
	broken bool // a fault in ~/.himem, which would make every shell miss the shims
}

// Doctor checks an installation and prints one line per check. A failure says what to do.
func (c Config) Doctor() error {
	if err := c.check(); err != nil {
		return err
	}
	d := &checkup{Config: c}
	if d.files() {
		tools := d.shims()
		d.job()
		d.agents(tools)
	}
	if d.failed > 0 {
		return fmt.Errorf("failed checks: %d", d.failed)
	}
	return nil
}

func (d *checkup) fail(what, action string) {
	d.failed++
	d.say("FAIL  %s. %s.", what, action)
}

func (d *checkup) report(ok bool, good, bad, action string) {
	if ok {
		d.say("ok    %s", good)
		return
	}
	d.fail(bad, action)
}

// files reports whether there is an installation to check further.
func (d *checkup) files() bool {
	before := d.failed
	for _, own := range slices.Concat(ownFolders, ownFiles) {
		path := d.at(own.name)
		name := d.short(path)
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrPermission):
			return false // the folder above has the wrong mode, which is reported
		case err != nil && (own.name == "." || own.name == "bin/himem"):
			d.fail("himem is not installed", reinstall)
			return false
		case err != nil:
			d.fail(name+" is missing", "Run `himem uninstall`, then `himem install`")
		case info.Mode().Type() != own.mode.Type():
			d.fail(name+" is not what himem made", moveAway)
			if own.mode.IsDir() {
				return false // what lies below it is not himem's to read
			}
		case info.Mode().Perm() != own.mode.Perm():
			d.fail(name+" has the wrong mode", reinstall)
		case own.name == "bin/himem" && info.Size() == 0:
			d.fail(name+" is empty", reinstall)
		}
	}
	if path, err := read(d.at("path.zsh")); err == nil && path.exists && path.text != pathZsh {
		d.fail(d.short(d.at("path.zsh"))+" has changed", reinstall)
	}
	var err error
	if d.rec, err = d.loadRecord(); err != nil {
		d.fail(err.Error(), "Correct that, then run `himem doctor`")
	} else if d.rec == nil {
		d.fail(d.short(d.at(recordName))+" is missing or damaged, so uninstall cannot take out what himem put in your files until now", reinstall+" to start a new one")
	}
	if d.broken = d.failed > before; d.broken {
		d.say("skip  what a shell finds, until these files are right")
	} else {
		d.say("ok    the files in %s are intact", d.short(d.at()))
	}
	return true
}

// shims returns the tools that should resolve to a shim.
func (d *checkup) shims() []string {
	var good, missing, stale []string
	for _, tool := range d.Tools {
		path := d.at("bin", tool)
		_, wanted := d.find(tool)
		switch {
		case wanted && isShim(path):
			good = append(good, tool)
		case wanted && exists(path):
			d.fail(d.short(path)+" is not what himem made", "Move it away, then run `himem install`")
		case wanted:
			missing = append(missing, tool)
		case isShim(path):
			stale = append(stale, tool)
		}
	}
	d.report(len(missing) == 0, fmt.Sprintf("%d tools have a shim", len(good)),
		"no shim for "+strings.Join(missing, ", "), reinstall)
	if len(stale) > 0 {
		d.fail("a shim is left for a tool that is not on PATH: "+strings.Join(stale, ", "), reinstall)
	}
	return good
}

func (d *checkup) job() {
	d.entry(target{d.plistPath(), "launchd"})
	on, err := d.loaded()
	if err != nil {
		d.fail(err.Error(), "Log in to this Mac's desktop and run `himem doctor` in a terminal there")
		return
	}
	d.report(on, "launchd knows "+d.Label, "launchd does not know "+d.Label,
		"Allow himem in System Settings > General > Login Items & Extensions, then run `himem install`")
}

// entry asks what install would do to the file.
func (d *checkup) entry(file target) (ok bool) {
	name, why := d.short(file.path), leave{}
	change, err := d.plan(d.rec, file)
	switch {
	case errors.As(err, &why):
		d.fail("himem does not work in "+name+": "+why.why, why.cure+", then run `himem install`")
	case err != nil:
		d.fail(err.Error(), "Correct that, then run `himem install`")
	default:
		d.report(change == nil, name+" has himem's entry", name+" lacks himem's entry, or has an old one", reinstall)
	}
	return change == nil && err == nil
}

func (d *checkup) agents(tools []string) {
	files, _ := d.agentFiles()
	broken := map[string]bool{}
	for _, file := range files {
		broken[file.path] = !d.entry(file)
		now, err := read(file.path)
		var settings struct{ DisableAllHooks bool }
		if err == nil && file.kind == "claude" && json.Unmarshal([]byte(now.text), &settings) == nil && settings.DisableAllHooks {
			d.fail(d.short(file.path)+" turns all hooks off, himem's included", "Remove disableAllHooks from it")
		}
		if file.kind == "codex" {
			d.override()
		}
	}
	probes := d.zshProbes()
	if isDir(d.ClaudeDir) {
		probes = append(probes, probe{who: "a Claude Code command", env: "CLAUDECODE=1", zdotdir: d.ZshDir, flag: "-c", prelude: d.envLine() + "\n"})
	}
	for _, p := range probes {
		if !d.broken && !broken[p.file] {
			problem, cure := d.ask(p, tools)
			d.report(problem == "", p.who+" finds the shims", problem, cure)
		}
	}
}

// override checks the file that Codex reads in place of AGENTS.md if there is any text in it.
func (d *checkup) override() {
	path := filepath.Join(d.CodexDir, "AGENTS.override.md")
	now, err := read(path)
	what := "Codex reads " + d.short(path) + " in place of AGENTS.md, and "
	switch {
	case err != nil:
		d.fail(what+"himem cannot: "+err.Error(), "Make it a file that you can read")
	case strings.TrimSpace(now.text) != "" && !codexMark.current(now.text):
		d.fail(what+"it lacks the whole himem block",
			"Copy the block from "+d.short(d.codexFile().path)+" into it, in place of any part of one")
	}
}
