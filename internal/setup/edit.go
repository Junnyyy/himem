package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// target is a file outside ~/.himem that install edits.
type target struct{ path, kind string }

func (c Config) claudeFile() target {
	return target{filepath.Join(c.ClaudeDir, "settings.json"), "claude"}
}
func (c Config) codexFile() target { return target{filepath.Join(c.CodexDir, "AGENTS.md"), "codex"} }

// codexOverride is what Codex reads in place of AGENTS.md. himem never edits it.
func (c Config) codexOverride() string { return filepath.Join(c.CodexDir, "AGENTS.override.md") }

// agentFiles returns the files of the installed agents, and what it skips. The Codex text comes
// after the zsh files that make it true.
func (c Config) agentFiles() (files []target, skipped []string) {
	if files = c.zshFiles(); len(c.zshAgents()) == 0 {
		files, skipped = nil, []string{"the zsh files: neither Codex nor OpenCode is installed"}
	}
	for _, file := range []target{c.codexFile(), c.claudeFile()} {
		if dir := filepath.Dir(file.path); isDir(dir) {
			files = append(files, file)
		} else {
			skipped = append(skipped, c.short(file.path)+": there is no such folder")
		}
	}
	return files, skipped
}

// everywhere returns each file that can hold an entry, also where the variables pointed before.
func (c Config) everywhere(rec *record) (files []target) {
	usual := c
	usual.ClaudeDir, usual.CodexDir, usual.ZshDir = filepath.Join(c.Home, ".claude"), filepath.Join(c.Home, ".codex"), c.Home
	for _, c := range []Config{c, usual} {
		files = append(files, c.zshFiles()...)
		files = append(files, target{c.plistPath(), "launchd"}, c.codexFile(), target{c.codexOverride(), "codex"}, c.claudeFile())
	}
	if rec != nil {
		for _, e := range rec.Files {
			files = append(files, target{e.Path, e.Kind})
			if e.Kind == "codex" {
				c.CodexDir = filepath.Dir(e.Path)
				files = append(files, target{c.codexOverride(), "codex"})
			}
		}
	}
	seen := map[target]bool{}
	return slices.DeleteFunc(files, func(file target) bool {
		again := seen[file]
		seen[file] = true
		return again
	})
}

// edit is what install has to do to one file.
type edit struct {
	now, without content // as it is, and with an old entry taken out
	entry        entry   // the new one
}

// plan returns nil for a file that holds today's entry, and a leave for one that the person has to
// correct first.
func (c Config) plan(rec *record, file target) (*edit, error) {
	mark := c.mark(file.kind)
	now, err := read(file.path)
	if err != nil || mark.current(now.text) {
		return nil, err
	}
	without := now
	if old := rec.file(file.path); old != nil {
		if without, err = c.takeOut(*old, now); err != nil {
			return nil, err
		}
	}
	if mark.has(without.text) {
		return nil, leave{"it holds a himem entry that is not the one himem wrote", "Delete " + mark.what}
	}
	check := func() error { return roomIn(filepath.Dir(file.path)) }
	if now.exists {
		check = func() error { return editable(file.path) }
	}
	if err := check(); err != nil {
		return nil, err
	}
	before := without.text
	if !without.exists {
		before = mark.blank
	}
	after, err := mark.add(before)
	if err != nil {
		return nil, err
	}
	return &edit{now, without, entry{file.path, file.kind, without.exists, []byte(before), []byte(after)}}, nil
}

// takeOut returns what a file holds without the entry e: the text from before the edit if nobody
// has changed the file since, and otherwise the text of now without the lines or hooks of e.
func (c Config) takeOut(e entry, now content) (content, error) {
	if !now.exists {
		return now, nil
	}
	before := string(e.Before)
	rest := before
	if now.text != string(e.After) {
		var err error
		if rest, err = c.mark(e.Kind).cut(now.text, e); err != nil {
			return now, err
		}
	}
	if rest == now.text || e.Existed || strings.TrimSpace(rest) != strings.TrimSpace(before) {
		return content{true, rest}, nil
	}
	// himem made the file, and nothing of the person's is in it. A link is the person's.
	if info, err := os.Lstat(e.Path); err != nil || info.Mode().IsRegular() {
		return content{}, err
	}
	if e.Kind == "launchd" {
		return now, nil
	}
	return content{true, rest}, nil
}

// clean takes one recorded entry out of its file. It fails if only an obstacle is in the way: the
// record has to stay until the entry is out. It leaves an entry that the person has changed.
func (c Config) clean(e entry) error {
	now, err := read(e.Path)
	if err != nil {
		return err
	}
	rest, err := c.takeOut(e, now)
	why := leave{}
	if errors.As(err, &why) {
		c.say("Left %s alone: %s.", c.short(e.Path), why)
		return nil
	}
	if err == nil {
		err = swap(e.Path, now, rest, 0)
	}
	if errors.As(err, &why) {
		return fmt.Errorf("%s: %w. %s", c.short(e.Path), why, why.cure)
	}
	switch {
	case err != nil || rest == now:
		return err
	case rest.exists:
		c.say("Removed himem from %s", c.short(e.Path))
	default:
		c.say("Deleted %s", c.short(e.Path))
	}
	return nil
}

// nameLeft says where an entry still is that himem could not or must not take out.
func (c Config) nameLeft(file target) (left bool) {
	mark := c.mark(file.kind)
	if now, err := read(file.path); err != nil || !mark.has(now.text) {
		return false
	}
	c.say("himem is still in %s. If you do not want that, delete %s.", c.short(file.path), mark.what)
	return true
}
