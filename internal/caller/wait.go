package caller

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const Greeting = "ok 1\n"

// enter takes the lock that tells the daemon that this command waits. It stays in place right up to
// exec, including on fail-open.
func enter(root string) (queue int, ok bool) {
	q, err := open(root+"/queue", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, false
	}
	cwd, _ := unix.Getwd()
	lk := unix.Flock_t{Type: unix.F_RDLCK, Start: int64(os.Getpid())<<44 | project(cwd), Len: 1}
	return q, unix.FcntlFlock(uintptr(q), unix.F_SETLK, &lk) == nil
}

func admit(root, label string, say func(string)) bool {
	for range 4 {
		fd := ring(root, label)
		if fd < 0 {
			return false
		}
		switch listen(fd, say, 90*time.Second) {
		case granted:
			return true
		case silent: // the daemon hangs, because a live one speaks every 30 s
			return false
		}
	}
	return false
}

func alive(root string) bool {
	fd, err := open(root+"/daemon.lock", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	lk := unix.Flock_t{Type: unix.F_WRLCK}
	return unix.FcntlFlock(uintptr(fd), unix.F_GETLK, &lk) == nil && lk.Type != unix.F_UNLCK
}

func open(path string, flags int, mode uint32) (int, error) {
	for {
		if fd, err := unix.Open(path, flags, mode); err != unix.EINTR {
			return fd, err
		}
	}
}

func ring(root, label string) int {
	const flags = unix.O_RDONLY | unix.O_NONBLOCK | unix.O_CLOEXEC | unix.O_NOFOLLOW
	bell, err := open(root+"/bell", flags, 0)
	if err != nil {
		return -1
	}
	defer unix.Close(bell)
	end := time.Now().Add(3 * time.Second)
	path := root + "/run/" + strconv.Itoa(os.Getpid())
	var check time.Time
	for delay := 100 * time.Microsecond; time.Now().Before(end); delay = min(20*time.Millisecond, delay*3/2) {
		if time.Now().After(check) {
			if !alive(root) {
				ctx, cancel := context.WithDeadline(context.Background(), end)
				err := exec.CommandContext(ctx, "/bin/launchctl", "kickstart", fmt.Sprintf("gui/%d/%s", os.Getuid(), label)).Run()
				cancel()
				if err != nil && !alive(root) {
					return -1
				}
			}
			check = time.Now().Add(500 * time.Millisecond)
		}
		if fd, err := unix.Open(path, flags, 0); err == nil {
			var greeting [len(Greeting)]byte
			var st unix.Stat_t
			if unix.Fstat(fd, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFIFO {
				if n, _ := unix.Read(fd, greeting[:]); n == len(greeting) && string(greeting[:]) == Greeting && unix.SetNonblock(fd, false) == nil {
					return fd
				}
			}
			unix.Close(fd)
		}
		time.Sleep(delay)
	}
	return -1
}

type answer int

const (
	ended answer = iota // the daemon is gone, and another can take over
	granted
	silent
)

func listen(fd int, say func(string), silence time.Duration) answer {
	// On Darwin poll and kevent can miss the last writer closing a FIFO.
	// Use a blocking read. A stuck reader dies at exec, even on timeout.
	lines := make(chan string)
	done := make(chan struct{})
	defer close(done)
	go func() {
		f := os.NewFile(uintptr(fd), "daemon")
		defer f.Close()
		defer close(lines)
		in := bufio.NewScanner(f)
		for in.Scan() {
			select {
			case lines <- in.Text():
			case <-done:
				return
			}
		}
	}()
	timer := time.NewTimer(silence)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				return ended
			}
			if line == "run" {
				return granted
			}
			if text, ok := strings.CutPrefix(line, "say "); ok {
				say(text)
			}
			timer.Reset(silence)
		case <-timer.C:
			return silent
		}
	}
}
