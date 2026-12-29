package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Uninstall takes out what Install put in and leaves the rest of each file as it is. Commands
// that are waiting run: their daemon is stopped before its files go.
func (c Config) Uninstall() error {
	if err := c.check(); err != nil {
		return err
	}
	rec, err := c.loadRecord()
	if err != nil {
		return err
	}
	loaded, err := c.loaded()
	if err != nil {
		return fmt.Errorf("%w. Nothing was removed", err)
	}
	here := isDir(c.at()) || loaded

	var errs []error
	for _, file := range c.editedFiles(rec) {
		errs = append(errs, c.clean(file))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%w. himem is still installed. Correct this and run uninstall again", err)
	}

	if loaded {
		if err := c.bootout(); err != nil {
			return err
		}
		c.say("Removed %s from launchd", c.Label)
	}
	if err := c.cleanPlist(rec); err != nil {
		return err
	}
	if !c.daemonGone() {
		return fmt.Errorf("the himem daemon is still running, and commands may be waiting for it. %s was kept. Run uninstall again", c.short(c.at()))
	}
	if err := c.removeOwn(); err != nil {
		return err
	}
	for _, folder := range slices.Backward(rec.Folders) {
		if os.Remove(folder) == nil {
			c.say("Deleted %s", c.short(folder))
		}
	}
	if !here {
		c.say("himem is not installed.")
		return nil
	}
	c.say("himem is removed. Commands that were waiting run now, unscheduled.")
	return nil
}

// editedFiles is every file install may have edited, under today's folders or the recorded ones.
func (c Config) editedFiles(rec record) []edited {
	files := slices.DeleteFunc(slices.Clone(rec.Files), func(e edited) bool { return marks[e.Kind] == nil })
	add := func(path, kind string) {
		if rec.file(path) == nil {
			files = append(files, edited{Path: path, Kind: kind})
		}
	}
	add(c.claudeFile())
	add(c.codexFile())
	for _, path := range c.zshFiles() {
		add(path, "zsh")
	}
	return files
}

func (c Config) clean(file edited) error {
	mark := marks[file.Kind]
	text, exists, err := read(file.Path)
	if err != nil {
		c.say("Left %s alone: %v.", c.short(file.Path), err)
		return nil
	}
	if !exists || !mark.has(text) {
		return nil
	}
	rest, err := mark.cut(text, file.Added)
	if why := leave(""); errors.As(err, &why) {
		c.say("Left %s alone: %s. Delete the himem entry by hand.", c.short(file.Path), why)
		return nil
	}
	if err != nil {
		return err
	}
	if rest != text {
		if err := c.putBack(file, mark, text, rest); err != nil {
			return err
		}
	}
	if mark.has(rest) {
		c.say("Left a himem entry in %s: %s. Delete it by hand if you do not want it.", c.short(file.Path), byHand)
	}
	return nil
}

func (c Config) putBack(file edited, mark mark, text, rest string) error {
	info, err := os.Lstat(file.Path)
	if err != nil {
		return err
	}
	if file.Created && info.Mode().IsRegular() && mark.empty(rest) {
		if err := os.Remove(file.Path); err != nil {
			return err
		}
		c.say("Deleted %s", c.short(file.Path))
		return nil
	}
	if err := rewrite(file.Path, text, rest); err != nil {
		return err
	}
	c.say("Removed himem from %s", c.short(file.Path))
	return nil
}

func (c Config) cleanPlist(rec record) error {
	path := c.plistPath()
	text, exists, err := read(path)
	if err != nil || !exists {
		return err
	}
	known := rec.file(path)
	if text != c.plist() && (known == nil || !slices.Contains(known.Added, text)) {
		c.say("Left %s alone: himem did not write what it holds. Delete it by hand if you do not want it.", c.short(path))
		return nil
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	c.say("Deleted %s", c.short(path))
	return nil
}

// removeOwn deletes ~/.himem by name, so a file that someone else put there survives. The
// record goes last, so an interrupted run can be repeated.
func (c Config) removeOwn() error {
	root := c.at()
	if !isDir(root) {
		return nil
	}
	entries, err := os.ReadDir(c.at("bin"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		path := c.at("bin", entry.Name())
		if entry.Name() == "himem" || strings.HasPrefix(entry.Name(), "himem.himem-") || isShim(path) {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	os.Remove(c.at("bin"))
	if err := os.RemoveAll(c.at("run")); err != nil {
		return err
	}
	for _, name := range []string{"queue", "bell", "daemon.lock", "path.zsh", "state.json", "history.json", "installed.json"} {
		// The daemon and the installer write beside a file and rename, so one may have a leftover.
		paths, err := filepath.Glob(globEscape(root) + "/" + name + "*")
		if err != nil {
			return err
		}
		for _, path := range paths {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	if left, err := os.ReadDir(root); err == nil && len(left) > 0 {
		c.say("Left %s: it holds %s, which himem did not make.", c.short(root), left[0].Name())
		return nil
	}
	if err := os.Remove(root); err != nil {
		return err
	}
	c.say("Deleted %s", c.short(root))
	return nil
}

func globEscape(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}
