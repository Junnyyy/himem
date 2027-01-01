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

type Config struct {
	Home      string
	ClaudeDir string
	CodexDir  string
	ZshDir    string
	Label     string
	Binary    string
	Tools     []string
	Path      string
	Launchctl func(args ...string) (output string, err error)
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

func (c Config) realFolders() error {
	for _, own := range ownFolders {
		if info, err := os.Lstat(c.at(own.name)); err == nil && !info.IsDir() {
			return notOurs(c.at(own.name))
		}
	}
	return nil
}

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

func (c Config) at(elem ...string) string {
	return filepath.Join(append([]string{c.Home, ".himem"}, elem...)...)
}

func (c Config) say(format string, args ...any) {
	fmt.Fprintf(c.Out, format+"\n", args...)
}

func (c Config) short(path string) string {
	if rest, ok := strings.CutPrefix(path, c.Home+"/"); ok {
		return "~/" + shownPath(rest)
	}
	return shownPath(path)
}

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
