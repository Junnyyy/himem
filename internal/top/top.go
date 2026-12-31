package top

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/state"
)

const (
	enter = "\x1b[?1049h\x1b[?25l\x1b[?7l" // alternate screen, no cursor, no wrapping
	leave = "\x1b[m\x1b[?7h\x1b[?25h\x1b[?1049l"
)

// Run shows the dashboard of `himem top` until the person leaves it. dir is ~/.himem.
func Run(dir string) error {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	before, err := unix.IoctlGetTermios(in, unix.TIOCGETA)
	if _, sizeErr := unix.IoctlGetWinsize(out, unix.TIOCGWINSZ); err != nil || sizeErr != nil || os.Getenv("TERM") == "dumb" {
		return errors.New("`himem top` draws on a terminal, and there is none here. `himem status` gives the same facts as text.")
	}
	raw := *before
	// ISIG is off too: Ctrl-Z would otherwise leave the shell with a raw terminal.
	raw.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Iflag &^= unix.IXON | unix.ICRNL
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, unix.SIGINT, unix.SIGTERM, unix.SIGHUP, unix.SIGQUIT)
	defer signal.Stop(stop)
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, unix.SIGWINCH)
	defer signal.Stop(resized)

	// A panic runs this as well, so its message lands on a working terminal.
	defer func() {
		_, _ = os.Stdout.WriteString(leave)
		_ = unix.IoctlSetTermios(in, unix.TIOCSETA, before)
	}()
	if err := unix.IoctlSetTermios(in, unix.TIOCSETA, &raw); err != nil {
		return fmt.Errorf("prepare the terminal: %w", err)
	}
	if _, err := os.Stdout.WriteString(enter); err != nil {
		return nil // the terminal is gone, and so is the person
	}

	pressed := make(chan []byte)
	go func() {
		defer close(pressed)
		for {
			keys := make([]byte, 64)
			n, err := os.Stdin.Read(keys)
			if err != nil || n == 0 {
				return
			}
			pressed <- keys[:n]
		}
	}()

	home, _ := os.UserHomeDir()
	d := dashboard{dir: dir, pen: pen{colour: os.Getenv("NO_COLOR") == "", home: home}}
	for {
		size, err := unix.IoctlGetWinsize(out, unix.TIOCGWINSZ)
		if err != nil {
			return nil
		}
		if size.Col == 0 || size.Row == 0 { // a terminal made by a program that never set a size
			size.Col, size.Row = 80, 24
		}
		drawn := time.Now()
		if _, err := os.Stdout.WriteString(d.frame(drawn, int(size.Col), int(size.Row))); err != nil {
			return nil
		}
		// Whole seconds are when the figures change. Half a second is the least time between
		// two frames, also while the person drags the corner of the window. A key gets its answer at once.
		next := time.NewTimer(max(500*time.Millisecond, time.Until(drawn.Truncate(time.Second).Add(time.Second))))
		for waiting := true; waiting; {
			select {
			case keys, open := <-pressed:
				quit := !open
				if open {
					d.helping, quit = press(keys, d.helping)
				}
				if quit {
					return nil
				}
				waiting = false
			case <-stop:
				return nil
			case <-resized:
				next.Reset(time.Until(drawn.Add(500 * time.Millisecond)))
			case <-next.C:
				waiting = false
			}
		}
		next.Stop()
	}
}

func press(keys []byte, helping bool) (help, quit bool) {
	const escape, controlC = 0x1b, 0x03
	if arrowOrOtherSequence := len(keys) > 1 && keys[0] == escape; arrowOrOtherSequence {
		return helping, false
	}
	for _, key := range keys {
		switch key {
		case 'q', 'Q', controlC:
			return helping, true
		case '?', 'h', 'H':
			helping = !helping
		case escape:
			helping = false
		}
	}
	return helping, false
}

// dashboard remembers the last frame, so that the next one holds only what changed.
type dashboard struct {
	dir     string
	pen     pen
	helping bool
	data    []byte
	last    state.State
	err     error

	lines []string
	w, h  int
}

// frame returns the bytes that bring the terminal up to date. It is empty when nothing changed.
func (d *dashboard) frame(now time.Time, w, h int) string {
	d.read()
	s := see(d.last, now)
	lines := screen(s, d.err, now, w, h, d.helping, d.pen)
	redraw := w != d.w || h != d.h
	var b strings.Builder
	for i, line := range lines {
		if redraw || line != d.lines[i] {
			fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[K", i+1, line)
		}
	}
	d.lines, d.w, d.h = lines, w, h
	return b.String()
}

func (d *dashboard) read() {
	data, err := load(d.dir)
	if err != nil {
		d.data, d.err = nil, err
		return
	}
	if d.data == nil || !bytes.Equal(data, d.data) {
		d.data = data
		d.last, d.err = parse(data)
	}
}
