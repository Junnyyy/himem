package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	folder = fs.ModeDir | 0o700
	pipe   = fs.ModeNamedPipe | 0o600
)

type own struct {
	name string
	mode fs.FileMode
}

// layout is what install makes in ~/.himem, in order. Shims go in bin, and the daemon adds more.
var layout = []own{
	{".", folder}, {"queue", 0o600}, {"daemon.lock", 0o600}, {"bell", pipe}, {"run", folder}, {"bin", folder},
	{"bin/himem", 0o755}, {"path.zsh", 0o600}, {recordName, 0o600},
}

var (
	temporary = regexp.MustCompile(`\.himem-[0-9]+$`) // a file on its way to its name
	reply     = regexp.MustCompile(`^run/[0-9]+$`)
)

// made reports whether himem or its daemon puts an entry with this name and type in ~/.himem.
func (c Config) made(name string, kind fs.FileMode) bool {
	if kind == fs.ModeSymlink {
		return filepath.Dir(name) == "bin" && isShim(c.at(name))
	}
	final := name
	if kind != fs.ModeDir {
		final = temporary.ReplaceAllString(name, "")
	}
	for _, own := range append(layout, own{"state.json", 0}, own{"history.json", 0}, own{"runs.jsonl", 0}) {
		if final == own.name {
			return kind == own.mode.Type()
		}
	}
	return kind == fs.ModeNamedPipe && reply.MatchString(final)
}

func isShim(path string) bool {
	target, err := os.Readlink(path)
	return err == nil && target == "himem"
}

// managed is every managed tool this Mac has. A shim for a missing tool would make scripts
// believe the tool is there.
func (c Config) managed() []string {
	return slices.DeleteFunc(slices.Clone(c.Tools), func(tool string) bool { _, ok := c.find(tool); return !ok })
}

func (c Config) staleShims(wanted []string) (stale []string, err error) {
	entries, err := os.ReadDir(c.at("bin"))
	for _, entry := range entries {
		if isShim(c.at("bin", entry.Name())) && !slices.Contains(wanted, entry.Name()) {
			stale = append(stale, entry.Name())
		}
	}
	return stale, err
}

func isFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func notOurs(path string) error {
	return fmt.Errorf("%s is not what himem made. Move it away and run this again", path)
}

// removeOwn deletes what himem made in ~/.himem and names what it leaves. The record goes last,
// so an interrupted run can be repeated.
func (c Config) removeOwn() error {
	root := c.at()
	if !exists(root) {
		return nil
	}
	if !isFolder(root) {
		c.say("Left %s: it is not a folder that himem made.", c.short(root))
		return nil
	}
	left, err := c.sweep(".")
	if err != nil {
		return err
	}
	if err := removeIfThere(c.at(recordName)); err != nil {
		return err
	}
	if len(left) > 0 {
		c.say("Left %s: it holds %s, which himem did not make.", c.short(root), strings.Join(left, ", "))
		return nil
	}
	if err := os.Remove(root); err != nil {
		return err
	}
	c.say("Deleted %s", c.short(root))
	return nil
}

// sweep empties a folder of what himem made, apart from the record, and returns the rest. It
// goes by name and type, so it never follows a link.
func (c Config) sweep(dir string) (left []string, err error) {
	entries, err := os.ReadDir(c.at(dir))
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := filepath.Join(dir, entry.Name())
		if name == recordName && entry.Type().IsRegular() {
			continue
		}
		if !c.made(name, entry.Type()) {
			left = append(left, name)
			continue
		}
		if entry.IsDir() {
			below, err := c.sweep(name)
			if err != nil {
				return nil, err
			}
			if left = append(left, below...); len(below) > 0 {
				continue
			}
		}
		if err := os.Remove(c.at(name)); err != nil {
			return nil, err
		}
	}
	return left, nil
}

func removeIfThere(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
