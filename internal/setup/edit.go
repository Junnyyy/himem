package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type target struct{ path, kind string }

func (c Config) claudeFile() target {
	return target{filepath.Join(c.ClaudeDir, "settings.json"), "claude"}
}
func (c Config) codexFile() target { return target{filepath.Join(c.CodexDir, "AGENTS.md"), "codex"} }

func (c Config) codexOverride() string { return filepath.Join(c.CodexDir, "AGENTS.override.md") }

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

type edit struct {
	now, withoutEntry content
	entry             entry
}

func (c Config) plan(rec *record, file target) (*edit, error) {
	mark := c.mark(file.kind)
	now, err := read(file.path)
	if err != nil || mark.current(now.text) {
		return nil, err
	}
	withoutEntry := now
	if old := rec.file(file.path); old != nil {
		if withoutEntry, err = c.takeOut(*old, now); err != nil {
			return nil, err
		}
	}
	if mark.has(withoutEntry.text) {
		return nil, leave{"it holds a himem entry that is not the one himem wrote", "Delete " + mark.what}
	}
	check := func() error { return roomIn(filepath.Dir(file.path)) }
	if now.exists {
		check = func() error { return editable(file.path) }
	}
	if err := check(); err != nil {
		return nil, err
	}
	before := withoutEntry.text
	if !withoutEntry.exists {
		before = mark.blank
	}
	after, err := mark.add(before)
	if err != nil {
		return nil, err
	}
	return &edit{now, withoutEntry, entry{file.path, file.kind, withoutEntry.exists, []byte(before), []byte(after)}}, nil
}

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
	if info, err := os.Lstat(e.Path); err != nil || info.Mode().IsRegular() {
		return content{}, err
	}
	if e.Kind == "launchd" {
		return now, nil
	}
	return content{true, rest}, nil
}

func (c Config) clean(e entry) error {
	now, err := read(e.Path)
	if err != nil {
		return err
	}
	rest, err := c.takeOut(e, now)
	var changedEntry leave
	if errors.As(err, &changedEntry) {
		c.say("Left %s alone: %s.", c.short(e.Path), changedEntry)
		return nil
	}
	if err != nil {
		return err
	}
	err = swap(e.Path, now, rest, 0)
	var blockedWrite leave
	if errors.As(err, &blockedWrite) {
		return fmt.Errorf("%s: %w. %s", c.short(e.Path), blockedWrite, blockedWrite.cure)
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

func (c Config) nameLeft(file target) (left bool) {
	mark := c.mark(file.kind)
	if now, err := read(file.path); err != nil || !mark.has(now.text) {
		return false
	}
	c.say("himem is still in %s. If you do not want that, delete %s.", c.short(file.path), mark.what)
	return true
}
