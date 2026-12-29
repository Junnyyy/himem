package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// Uninstall takes out what the record says that Install put in, and leaves the rest of each file
// as it is. Without a record it changes no file of the person's. Commands that are waiting run:
// their daemon is stopped before its files go.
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
	rec, err := c.loadRecord()
	if err != nil {
		return err
	}
	foreign, err := c.foreign(rec, loaded)
	if err != nil {
		return err
	}
	here := exists(c.at("bin", "himem")) || exists(c.at(recordName)) || loaded && !foreign
	if rec == nil {
		if here {
			c.say("himem has no record of what it changed outside ~/.himem, so it changes nothing there.")
		}
		rec = &record{}
	}

	var errs []error
	for _, e := range rec.Files {
		if e.Kind != "launchd" {
			errs = append(errs, c.clean(e))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%w. himem is still installed. Correct this and run uninstall again", err)
	}
	if loaded && !foreign {
		if err := c.bootout(); err != nil {
			return err
		}
		c.say("Removed %s from launchd", c.Label)
	}
	if foreign {
		c.say("Left the launchd job %s alone: nothing shows that himem made it.", c.Label)
	}
	if plist := rec.file(c.plistPath()); plist != nil {
		if err := c.clean(*plist); err != nil {
			return err
		}
	}
	if err := c.daemonGone(); err != nil {
		return fmt.Errorf("%w. %s was kept. Run uninstall again", err, c.short(c.at()))
	}
	if err := c.removeOwn(rec.Folders); err != nil {
		return err
	}

	files := append(c.zshFiles(), target{c.plistPath(), "launchd"}, c.codexFile(), c.claudeFile())
	for _, e := range rec.Files {
		if file := (target{e.Path, e.Kind}); !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	for _, file := range files {
		here = c.nameLeft(file) || here
	}
	if !here {
		c.say("himem is not installed.")
		return nil
	}
	c.say("himem is removed. Commands that were waiting run now, unscheduled.")
	return nil
}

// removeOwn deletes what himem made in ~/.himem, and the folders that it made elsewhere if they
// are empty. The record goes last, so an interrupted run can be repeated.
func (c Config) removeOwn(folders []string) error {
	left, err := c.sweep(".")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(left) > 0 {
		c.say("Left %s: it holds %s, which himem did not make.", c.short(c.at()), strings.Join(left, ", "))
	}
	rmdir := func(path string) {
		if unix.Rmdir(path) == nil { // not if it holds anything, or is a link now
			c.say("Deleted %s", c.short(path))
		}
	}
	for _, folder := range slices.Backward(folders) {
		rmdir(folder)
	}
	if info, err := os.Lstat(c.at(recordName)); err == nil && info.Mode().IsRegular() {
		if err := os.Remove(c.at(recordName)); err != nil {
			return err
		}
	}
	rmdir(c.at())
	return nil
}
