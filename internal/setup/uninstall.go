package setup

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"golang.org/x/sys/unix"
)

// Uninstall takes out what Install put in and leaves the rest of each file as it is. Commands
// that are waiting run: their daemon is stopped before its files go.
func (c Config) Uninstall() error {
	release, err := c.begin()
	if err != nil {
		return err
	}
	defer release()
	loaded, err := c.loaded()
	if err != nil {
		return fmt.Errorf("%w. Nothing was removed", err)
	}
	rec, saved, err := c.loadRecord()
	if err != nil {
		return err
	}
	here := loaded || c.installed()
	lost := c.lostRecord(saved)
	if lost {
		c.say("The record of what himem changed is lost, so himem looks for its entries in the folders it would use now.")
	}

	var errs []error
	var job edited
	for _, file := range c.editedFiles(rec) {
		if file.Kind == "launchd" {
			job = file
			continue
		}
		err := c.clean(file)
		if err != nil && !lost && rec.file(file.Path) == nil {
			c.say("Left %s alone: %v.", c.short(file.Path), err)
			continue
		}
		errs = append(errs, err)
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
	if err := c.clean(job); err != nil {
		return err
	}
	if err := c.daemonGone(); err != nil {
		return fmt.Errorf("%w. %s was kept. Run uninstall again", err, c.short(c.at()))
	}
	if err := c.removeOwn(); err != nil {
		return err
	}
	for _, folder := range slices.Backward(rec.Folders) {
		if unix.Rmdir(folder) == nil { // and not a link that is there now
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
	files := slices.DeleteFunc(slices.Clone(rec.Files), func(e edited) bool { return c.mark(e.Kind) == nil })
	add := func(path, kind string) {
		if rec.file(path) == nil {
			files = append(files, edited{Path: path, Kind: kind})
		}
	}
	add(c.plistFile())
	add(c.claudeFile())
	add(c.codexFile())
	for _, path := range c.zshFiles() {
		add(path, "zsh")
	}
	return files
}

func (c Config) clean(file edited) error {
	mark := c.mark(file.Kind)
	now, err := read(file.Path)
	if err != nil {
		return err
	}
	if !now.exists || !mark.has(now.text) {
		return nil
	}
	rest, err := mark.cut(now.text, file.Versions)
	why := leave("")
	if errors.As(err, &why) {
		c.say("Left %s alone: %s. Take himem out of it by hand if you do not want it.", c.short(file.Path), why)
		return nil
	}
	if err != nil {
		return err
	}
	if rest != now.text {
		err := c.putBack(file, mark, now, rest)
		if errors.As(err, &why) {
			c.say("Left %s alone: %s. Take himem out of it by hand if you do not want it.", c.short(file.Path), why)
			return nil
		}
		if err != nil {
			return err
		}
	}
	if mark.has(rest) {
		c.say("Left a himem entry in %s: %s. Delete it by hand if you do not want it.", c.short(file.Path), byHand)
	}
	return nil
}

func (c Config) putBack(file edited, mark mark, now content, rest string) error {
	info, err := os.Lstat(file.Path)
	if err != nil {
		return err
	}
	to, done := content{exists: true, text: rest}, "Removed himem from %s"
	if file.Created && info.Mode().IsRegular() && mark.empty(rest) {
		to, done = content{}, "Deleted %s"
	}
	if err := swap(file.Path, now, to, 0); err != nil {
		return err
	}
	c.say(done, c.short(file.Path))
	return nil
}
