package caller

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/words"
)

// Notices are the lines the shim may need when the daemon cannot speak for it.
type Notices struct {
	Stopped, Unscheduled, Starting, Missing, Failed string
}

// realTool looks for the tool as a shell would if himem were not there.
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
		// Another copy of himem has shims too, and each would exec the other for ever.
		if link, _ := os.Readlink(file); filepath.Base(link) == "himem" {
			continue
		}
		st, err := os.Stat(file)
		if err == nil && st.Mode().IsRegular() && !os.SameFile(st, self) && unix.Access(file, unix.X_OK) == nil {
			return file
		}
	}
	return ""
}

// installPath is the PATH of `himem install`. A parent can find a shim on its own PATH and start it
// with another one, or with none. A PATH that has the shims but not the tool is different: there
// the tool is missing without himem too.
func installPath(root, path string) string {
	if slices.Contains(filepath.SplitList(path), root+"/bin") {
		return ""
	}
	const system = "/usr/bin:/bin"
	saved, _ := os.ReadFile(root + "/path")
	if len(saved) == 0 {
		return system // an empty entry would mean the current folder
	}
	return string(saved) + ":" + system
}

// Name is the tool that a path to a shim stands for. APFS ignores case, so `Make` starts the shim
// of make.
func Name(path string) string { return strings.ToLower(filepath.Base(path)) }

// Shim returns only when it found no tool or exec itself failed.
func Shim(exe, name, root, label string, notices Notices) int {
	path := os.Getenv("PATH")
	tool := cmp.Or(realTool(exe, name, path), realTool(exe, name, installPath(root, path)))
	if tool == "" {
		writeLine(2, notices.Missing, patience)
		return 127
	}
	absent := missingInterpreter(tool)
	if root != "" && os.Getenv("HIMEM") != "off" && Family(append([]string{name}, os.Args[1:]...)) != "" && absent == "" {
		if wait(root, label, notices) {
			argv := scheduled(tool)
			unix.Exec(argv[0], argv, os.Environ())
			printLine(notices.Unscheduled, 0)
		}
	}
	err := unix.Exec(tool, os.Args, os.Environ())
	if err == unix.ENOEXEC { // a script without #!, which shells and execvp give to sh
		err = unix.Exec("/bin/sh", append([]string{"sh", tool}, os.Args[1:]...), os.Environ())
	}
	why := err.Error()
	if absent != "" {
		why = absent + ": bad interpreter: " + why
	}
	writeLine(2, notices.Failed+" "+words.Name(tool+": "+why), patience)
	return 126
}

func scheduled(tool string) []string {
	argv := []string{"/usr/sbin/taskpolicy", "-c", "utility"}
	var dyld []string
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "DYLD_") {
			dyld = append(dyld, v)
		}
	}
	if dyld == nil {
		argv = append(argv, tool)
	} else {
		// macOS takes these variables from taskpolicy, so env sets them again behind it.
		dir, name := filepath.Split(tool) // Dir would shorten link/.. to another folder
		argv = append(argv, "/usr/bin/env", "-P", dir)
		argv = append(append(argv, dyld...), name)
	}
	return append(argv, os.Args[1:]...)
}

// missingInterpreter names the program of a #! line when it does not exist, as after a Python
// environment has moved. taskpolicy would report that with a status and a message of its own.
func missingInterpreter(tool string) string {
	f, err := os.Open(tool)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 512) // the kernel reads no more
	n, _ := f.Read(head)
	line, _, _ := strings.Cut(string(head[:n]), "\n")
	rest, script := strings.CutPrefix(line, "#!")
	if fields := strings.Fields(rest); script && len(fields) > 0 {
		if _, err := os.Stat(fields[0]); errors.Is(err, fs.ErrNotExist) {
			return fields[0]
		}
	}
	return ""
}

func wait(root, label string, n Notices) bool {
	// Catch SIGPIPE only for the wait. SIG_IGN would survive exec.
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, unix.SIGPIPE)
	defer signal.Stop(pipe)
	stop := make(chan os.Signal, 1)
	// SIGALRM is how `perl -e 'alarm 60; exec @ARGV'` sets a time limit.
	for _, sig := range []os.Signal{unix.SIGINT, unix.SIGTERM, unix.SIGHUP, unix.SIGQUIT, unix.SIGALRM, unix.SIGUSR1, unix.SIGUSR2} {
		if !signal.Ignored(sig) { // as under nohup, or for `cmd &` in a script
			signal.Notify(stop, sig)
		}
	}
	done := make(chan struct{})
	go func() {
		if sig, ok := <-stop; ok {
			printLine(n.Stopped, patience)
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
		if starting {
			printLine(line, patience)
		} else {
			printLine(line, 0)
		}
	}) {
		// The replacement daemon may have lost the state file, too.
		if queued && !starting {
			printLine(n.Starting, patience)
		}
		return true
	}
	printLine(n.Unscheduled, patience)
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

// patience is how long a command waits for stderr to take the line that says it starts, or the last
// line before it exits. An agent has read that without the first line the command did nothing. The
// second line says why it did nothing, and macOS drops a write that is still going on at the exit.
const patience = time.Second

// printLine is for a line beside the output of the tool, which it must not mix with.
func printLine(line string, patience time.Duration) {
	if !merged(1, 2) {
		writeLine(2, line, patience)
	}
}

// writeLine gives up on the line if the file does not take it in time.
func writeLine(file int, line string, patience time.Duration) {
	// Changing O_NONBLOCK here would also change the shell's open file.
	// Bound even a write that races another writer for the last space.
	fd := []unix.PollFd{{Fd: int32(file), Events: unix.POLLOUT}}
	end := time.Now().Add(patience)
	n, err := unix.Poll(fd, int(patience.Milliseconds()))
	for err == unix.EINTR {
		n, err = unix.Poll(fd, max(0, int(time.Until(end).Milliseconds())))
	}
	if n != 1 || fd[0].Revents&unix.POLLOUT == 0 {
		return
	}
	done := make(chan struct{})
	go func() {
		unix.Write(file, []byte(line+"\n"))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(max(time.Until(end), 20*time.Millisecond)):
	}
}
