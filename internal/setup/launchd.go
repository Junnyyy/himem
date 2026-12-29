package setup

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// launchd kills a job that ignores the request to stop after a time that it does not promise: 5 s on
// macOS 27.
var stopTimeout = 25 * time.Second

func (c Config) plistPath() string {
	return filepath.Join(c.Home, "Library", "LaunchAgents", c.Label+".plist")
}

func (c Config) plist() string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>daemon</string>
	</array>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>ThrottleInterval</key>
	<integer>1</integer>
</dict>
</plist>
`, escape(c.Label), escape(c.at("bin", "himem")))
}

// plistMark is for a file that is himem's from the first byte to the last. One that differs from
// the record is not taken apart.
func (c Config) plistMark() mark {
	path := c.at("bin", "himem")
	program := "<string>" + escape(path) + "</string>"
	// `defaults write` turns the file into a binary one.
	binary := func(text string) bool {
		cmd := exec.Command("/usr/bin/plutil", "-extract", "ProgramArguments.0", "raw", "-o", "-", "-")
		cmd.Stdin = strings.NewReader(text)
		out, err := cmd.Output()
		return err == nil && strings.TrimSuffix(string(out), "\n") == path
	}
	return mark{
		what:    "that file",
		current: func(text string) bool { return text == c.plist() },
		has: func(text string) bool {
			return strings.Contains(text, program) || strings.HasPrefix(text, "bplist") && binary(text)
		},
		add: func(text string) (string, error) {
			if text != "" {
				return "", leave{"himem did not write it", "Move it away"}
			}
			return c.plist(), nil
		},
		cut: func(text string, _ entry) (string, error) { return text, nil },
	}
}

// foreign reports whether the job, or the file that would describe it, belongs to someone else.
func (c Config) foreign(rec *record, loaded bool) (bool, error) {
	plist, err := read(c.plistPath())
	known := rec.file(c.plistPath()) != nil
	switch {
	case plist.exists:
		return !c.plistMark().has(plist.text), nil
	case known:
		return false, err
	}
	return loaded, nil
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (c Config) domain() string  { return fmt.Sprintf("gui/%d", os.Getuid()) }
func (c Config) service() string { return c.domain() + "/" + c.Label }

// notFound is how launchctl exits for a label that launchd does not know.
const notFound = 113

// loaded asks whether launchd knows the job. A question that fails is not a no: launchctl also
// exits with an error when it cannot reach the person's login session.
func (c Config) loaded() (bool, error) {
	out, err := c.Launchctl("print", c.service())
	if err == nil {
		return true, nil
	}
	if exit, ok := errors.AsType[interface {
		error
		ExitCode() int
	}](err); ok && exit.ExitCode() == notFound {
		return false, nil
	}
	return false, fmt.Errorf("launchd did not say whether it knows %s: %w %s", c.Label, err, strings.TrimSpace(out))
}

func (c Config) bootstrap() error {
	out, err := c.Launchctl("bootstrap", c.domain(), c.plistPath())
	if err != nil {
		return fmt.Errorf("launchctl bootstrap: %w %s", err, strings.TrimSpace(out))
	}
	return nil
}

// bootout returns once launchd has let go of the job. launchctl itself may return sooner, and
// with an error for a job that is still stopping.
func (c Config) bootout() error {
	out, err := c.Launchctl("bootout", c.service())
	if !eventually(func() bool { on, err := c.loaded(); return !on && err == nil }) {
		return fmt.Errorf("launchd did not let go of %s: %v %s", c.Label, err, strings.TrimSpace(out))
	}
	return nil
}

// daemonGone waits for the daemon's end. Until then a waiting command listens to it, and after
// that the command sees the end of the file, fails to start a daemon, and runs.
func (c Config) daemonGone() error {
	var err error
	if eventually(func() bool { var on bool; on, err = locked(c.at("daemon.lock")); return !on }) {
		return err
	}
	return errors.New("the himem daemon is still running, and commands may be waiting for it")
}

func eventually(done func() bool) bool {
	for end := time.Now().Add(stopTimeout); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// locked asks without taking the lock, which would look like a daemon to a caller. F_GETLK
// reports both kinds of lock on macOS. Opening does not wait, in case the file is a pipe.
func locked(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return false, notOurs(path)
	}
	lock := unix.Flock_t{Type: unix.F_WRLCK}
	err = unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lock)
	return lock.Type != unix.F_UNLCK, err
}
