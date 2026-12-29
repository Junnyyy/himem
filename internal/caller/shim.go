package caller

import (
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Notices are the lines the shim may need when the daemon cannot speak for it.
type Notices struct {
	Stopped, Unscheduled, Starting, Missing, Failed string
}

func realTool(exe, name, path string) string {
	self, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	for _, dir := range filepath.SplitList(path) {
		// Keep a slash even for the current directory. taskpolicy uses PATH
		// for bare names, which would put the shim back in the search.
		if dir == "" {
			dir = "."
		}
		file := dir + "/" + name
		st, err := os.Stat(file)
		if err == nil && st.Mode().IsRegular() && !os.SameFile(st, self) && unix.Access(file, unix.X_OK) == nil {
			return file
		}
	}
	return ""
}

// Shim returns only when exec itself failed.
func Shim(exe, root, label string, notices Notices) int {
	tool := realTool(exe, filepath.Base(os.Args[0]), os.Getenv("PATH"))
	if tool == "" {
		printLine(notices.Missing)
		return 127
	}
	argv := append([]string{tool}, os.Args[1:]...)
	if root != "" && os.Getenv("HIMEM") != "off" && Family(os.Args) != "" {
		if wait(root, label, notices) {
			const policy = "/usr/sbin/taskpolicy"
			unix.Exec(policy, append([]string{policy, "-c", "utility"}, argv...), os.Environ())
			printLine(notices.Unscheduled)
		}
	}
	unix.Exec(tool, argv, os.Environ())
	printLine(notices.Failed)
	return 126
}

func wait(root, label string, n Notices) bool {
	// Catch SIGPIPE only for the wait. SIG_IGN would survive exec.
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, unix.SIGPIPE)
	defer signal.Stop(pipe)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, unix.SIGINT, unix.SIGTERM, unix.SIGHUP, unix.SIGQUIT)
	done := make(chan struct{})
	go func() {
		if sig, ok := <-stop; ok {
			printLine(n.Stopped)
			os.Exit(128 + int(sig.(unix.Signal)))
		}
		close(done)
	}()
	// Drain a signal already accepted for this wait before crossing exec.
	defer func() {
		signal.Stop(stop)
		close(stop)
		<-done
	}()
	queued, starting := false, false
	if admit(root, label, func(line string) {
		queued = true
		starting = strings.HasPrefix(line, "himem: starting ")
		printLine(line)
	}) {
		// The replacement daemon may have lost the state file, too.
		if queued && !starting {
			printLine(n.Starting)
		}
		return true
	}
	printLine(n.Unscheduled)
	return false
}

func merged(out, err int) bool {
	var a, b unix.Stat_t
	if unix.Fstat(err, &b) != nil || unix.Fstat(out, &a) != nil {
		return false
	}
	kind := b.Mode & unix.S_IFMT
	return (kind == unix.S_IFIFO || kind == unix.S_IFSOCK) && a.Dev == b.Dev && a.Ino == b.Ino
}

func printLine(line string) {
	if merged(1, 2) {
		return
	}
	// Changing O_NONBLOCK here would also change the shell's open file.
	// Bound even a write that races another writer for the last space.
	fd := []unix.PollFd{{Fd: 2, Events: unix.POLLOUT}}
	if n, _ := unix.Poll(fd, 0); n != 1 || fd[0].Revents&unix.POLLOUT == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		unix.Write(2, []byte(line+"\n"))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Millisecond):
	}
}
