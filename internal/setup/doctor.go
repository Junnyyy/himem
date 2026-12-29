package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	reinstall = "Run `himem install`"
	moveAway  = "Move it away, then run `himem uninstall` and `himem install`"
)

type checkup struct {
	Config
	rec    record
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
		d.claude(tools)
		d.codex()
		d.zsh(tools)
	}
	return d.result()
}

func (d *checkup) result() error {
	switch d.failed {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("1 check failed")
	}
	return fmt.Errorf("%d checks failed", d.failed)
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
	if exists(d.at()) && !isFolder(d.at()) {
		d.fail(d.short(d.at())+" is not what himem made", moveAway)
		return false
	}
	before := d.failed
	for _, own := range layout {
		path := d.at(own.name)
		name := d.short(path)
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrPermission):
			return false // the folder above has the wrong mode, which is reported
		case err != nil && own.name == recordName:
			continue
		case err != nil && (own.name == "." || own.name == "bin/himem"):
			d.fail("himem is not installed", reinstall)
			return false
		case err != nil && own.name == "path.zsh":
			d.fail(name+" is missing", reinstall)
		case err != nil:
			d.fail(name+" is missing", "Run `himem uninstall`, then `himem install`")
		case info.Mode().Type() != own.mode.Type():
			d.fail(name+" is not what himem made", moveAway)
		case info.Mode().Perm() != own.mode.Perm():
			d.fail(name+" has the wrong mode", reinstall)
		case own.name == "bin/himem" && info.Size() == 0:
			d.fail(name+" is empty", reinstall)
		}
	}
	if path, err := read(d.at("path.zsh")); err == nil && path.exists && path.text != pathZsh {
		d.fail(d.short(d.at("path.zsh"))+" has changed", reinstall)
	}
	if rec, saved, err := d.loadRecord(); err == nil {
		d.rec = rec
		if d.lostRecord(saved) {
			d.fail(d.short(d.at(recordName))+" is missing or damaged, so himem no longer knows every change it made", reinstall+" to start a new one")
		}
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
	var tools, missing []string
	wanted := d.managed()
	for _, tool := range wanted {
		path := d.at("bin", tool)
		switch {
		case isShim(path):
			tools = append(tools, tool)
		case exists(path):
			d.fail(d.short(path)+" is not what himem made", "Move it away, then run `himem install`")
		default:
			missing = append(missing, tool)
		}
	}
	d.report(len(missing) == 0, fmt.Sprintf("%d tools have a shim", len(tools)),
		"no shim for "+strings.Join(missing, ", "), reinstall)
	if stale, err := d.staleShims(wanted); err == nil && len(stale) > 0 {
		d.fail("a shim is left for a tool that is not on PATH: "+strings.Join(stale, ", "), reinstall)
	}
	return tools
}

func (d *checkup) job() {
	d.entry(d.plistFile())
	on, err := d.loaded()
	if err != nil {
		d.fail(err.Error(), "Log in to this Mac's desktop and run `himem doctor` in a terminal there")
		return
	}
	d.report(on, "launchd knows "+d.Label, "launchd does not know "+d.Label,
		"Allow himem in System Settings > General > Login Items & Extensions, then run `himem install`")
}

// entry asks what install would do to the file.
func (d *checkup) entry(path, kind string) (ok bool) {
	name, why := d.short(path), leave("")
	edit, err := d.plan(d.rec, path, kind)
	switch {
	case errors.Is(err, byHand):
		d.fail(fmt.Sprintf("himem has no working entry in %s: %s", name, byHand), "Delete that entry, then run `himem install`")
	case errors.Is(err, notWritten):
		d.fail(fmt.Sprintf("himem cannot use %s: %s", name, notWritten), "Move it away, then run `himem install`")
	case errors.As(err, &why):
		d.fail(fmt.Sprintf("himem has no entry in %s: %s", name, why), "Correct the file, then run `himem install`")
	case err != nil:
		d.fail(err.Error(), "Correct that, then run `himem install`")
	default:
		d.report(edit == nil, name+" has himem's entry", name+" lacks himem's entry, or has an old one", reinstall)
		return edit == nil
	}
	return false
}

func (d *checkup) claude(tools []string) {
	if !isDir(d.ClaudeDir) {
		return
	}
	d.entry(d.claudeFile())
	path, _ := d.claudeFile()
	if now, err := read(path); err == nil {
		if settings, ok := decode(now.text).(map[string]any); ok && settings["disableAllHooks"] == true {
			d.fail(d.short(path)+" turns all hooks off, himem's included", "Remove disableAllHooks from it")
		}
	}
	d.probe(probe{who: "a Claude Code command", env: "CLAUDECODE=1", zdotdir: d.ZshDir, flag: "-c", prelude: d.envLine() + "\n"}, tools)
}

func (d *checkup) codex() {
	if !isDir(d.CodexDir) {
		return
	}
	d.entry(d.codexFile())
	other := filepath.Join(d.CodexDir, "AGENTS.override.md")
	now, err := read(other)
	if err != nil || strings.TrimSpace(now.text) == "" {
		return
	}
	if after, _, err := codexMark.add(now.text, nil); err != nil || after != now.text {
		d.fail("Codex reads "+d.short(other)+" in place of AGENTS.md, and it lacks the whole himem block",
			"Copy the block from "+d.short(d.CodexDir)+"/AGENTS.md into it, in place of any part of one")
	}
}

func (d *checkup) zsh(tools []string) {
	if len(d.zshAgents()) == 0 {
		return
	}
	lacking := map[string]bool{}
	for _, path := range d.zshFiles() {
		lacking[path] = !d.entry(path, "zsh")
	}
	for _, p := range d.zshProbes() {
		if !lacking[p.file] {
			d.probe(p, tools)
		}
	}
}

func (d *checkup) probe(p probe, tools []string) {
	if d.broken {
		return
	}
	problem, cure := d.ask(p, tools)
	d.report(problem == "", p.who+" finds the shims", problem, cure)
}
