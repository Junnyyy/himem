package setup

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

const (
	folder = fs.ModeDir | 0o700
	pipe   = fs.ModeNamedPipe | 0o600
)

type own struct {
	name string
	mode fs.FileMode
}

var (
	ownFolders = []own{{".", folder}, {"run", folder}, {"bin", folder}}
	ownFiles   = []own{{"queue", 0o600}, {"daemon.lock", 0o600}, {"bell", pipe}, {"bin/himem", 0o755}, {"path.zsh", 0o600}, {"path", 0o600}}
	laterFiles = []own{{recordName, 0o600}, {"state.json", 0o600}, {"history.json", 0o600}, {"runs.jsonl", 0o600}}
)

var (
	temporary = regexp.MustCompile(`\.himem-[0-9]{1,10}$`)
	reply     = regexp.MustCompile(`^run/[0-9]+$`)
)

func (c Config) made(name string, kind fs.FileMode) bool {
	if kind == fs.ModeSymlink {
		dir, tool := filepath.Split(name)
		return dir == "bin/" && slices.Contains(c.Tools, tool) && isShim(c.at(name))
	}
	if kind != fs.ModeDir {
		name = temporary.ReplaceAllString(name, "")
	}
	return kind == fs.ModeNamedPipe && reply.MatchString(name) ||
		slices.ContainsFunc(slices.Concat(ownFolders, ownFiles, laterFiles), func(own own) bool { return own.name == name && own.mode.Type() == kind })
}

func isShim(path string) bool {
	target, err := os.Readlink(path)
	return err == nil && target == "himem"
}

func (c Config) managed() []string {
	return slices.DeleteFunc(slices.Clone(c.Tools), func(tool string) bool { _, ok := c.find(tool); return !ok })
}

func notOurs(path string) error {
	return fmt.Errorf("%s is not what himem made. Move it away and run this again", path)
}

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
