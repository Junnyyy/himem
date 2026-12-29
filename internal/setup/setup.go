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

	"golang.org/x/sys/unix"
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

// realFolders fails when a folder of himem is something else, such as a link to a folder of the
// person. Everything below it would then be theirs, the record included.
func (c Config) realFolders() error {
	for _, dir := range []string{".", "bin", "run"} {
		if info, err := os.Lstat(c.at(dir)); err == nil && !info.IsDir() {
			return notOurs(c.at(dir))
		}
	}
	return nil
}

// begin checks the configuration and the folders, and keeps other installs and uninstalls out until release. A
// lock on the home folder itself needs no file, and ends with the process.
func (c Config) begin() (release func(), err error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	home, err := os.Open(c.Home)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(home.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		home.Close()
		if err == unix.EWOULDBLOCK {
			return nil, errors.New("another himem install or uninstall is running. Run this again when it has ended")
		}
		return nil, fmt.Errorf("%s cannot be locked: %w", c.Home, err)
	}
	release = func() {
		// Closing is not enough while a child that has yet to exec holds a copy.
		_ = unix.Flock(int(home.Fd()), unix.LOCK_UN)
		home.Close()
	}
	if err := c.realFolders(); err != nil {
		release()
		return nil, err
	}
	return release, nil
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
