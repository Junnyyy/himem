// Package setup puts himem in the path of coding agents and takes it out again.
// It edits files that belong to a person, so every edit is one it can reverse byte for byte.
package setup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Config is everything setup needs from outside. Folders are absolute.
type Config struct {
	Home      string
	ClaudeDir string // CLAUDE_CONFIG_DIR, or ~/.claude
	CodexDir  string // CODEX_HOME, or ~/.codex
	ZshDir    string // ZDOTDIR, or the home folder
	Label     string // launchd job
	Binary    string // the himem to install
	Tools     []string
	Path      string                                          // where to look for the tools
	Launchctl func(args ...string) (output string, err error) // the error of exec.Cmd, for its exit code
	Out       io.Writer
}

func (c Config) check() error {
	for _, dir := range []string{c.Home, c.ClaudeDir, c.CodexDir, c.ZshDir} {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("%q is not an absolute path", dir)
		}
	}
	if os.Getuid() == 0 {
		return errors.New("run himem as yourself, without sudo, or your own files would belong to root")
	}
	return nil
}

// at names a path inside himem's own folder.
func (c Config) at(elem ...string) string {
	return filepath.Join(append([]string{c.Home, ".himem"}, elem...)...)
}

// installed reports whether an install left something behind, complete or not.
func (c Config) installed() bool {
	return exists(c.at("bin", "himem")) || exists(c.at(recordName))
}

func (c Config) say(format string, args ...any) {
	fmt.Fprintf(c.Out, format+"\n", args...)
}

func (c Config) short(path string) string {
	if rest, ok := strings.CutPrefix(path, c.Home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// find looks for a tool the way a shell would if himem were not there.
func (c Config) find(tool string) (string, bool) {
	himem, _ := os.Stat(c.at("bin", "himem"))
	for _, dir := range filepath.SplitList(c.Path) {
		path := filepath.Join(dir, tool)
		info, err := os.Stat(path)
		if err != nil || !filepath.IsAbs(dir) || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
			continue
		}
		if himem == nil || !os.SameFile(info, himem) {
			return path, true
		}
	}
	return "", false
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
