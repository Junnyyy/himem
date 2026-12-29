package setup

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The test binary stands in for the daemon: locks belong to a process, so it must be another one.
func TestMain(m *testing.M) {
	if root := os.Getenv("HIMEM_TEST_DAEMON"); root != "" {
		fakeDaemon(root, os.Getenv("HIMEM_TEST_LOCK"))
		return
	}
	os.Exit(m.Run())
}

func fakeDaemon(root, kind string) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	lock, err := os.OpenFile(filepath.Join(root, "daemon.lock"), os.O_RDWR, 0)
	if err != nil {
		panic(err)
	}
	if kind == "flock" {
		err = unix.Flock(int(lock.Fd()), unix.LOCK_EX)
	} else {
		err = unix.FcntlFlock(lock.Fd(), unix.F_SETLK, &unix.Flock_t{Type: unix.F_WRLCK})
	}
	if err != nil {
		panic(err)
	}
	caller, err := os.OpenFile(filepath.Join(root, "run", "811"), os.O_RDWR, 0)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(caller, "ok 1")
	fmt.Println("up")
	<-stop
	time.Sleep(100 * time.Millisecond) // launchctl can return before the daemon is gone
	lock.Close()
}

func startDaemon(t *testing.T, m *mac, kind string) *exec.Cmd {
	t.Helper()
	if err := unix.Mkfifo(m.at("run", "811"), 0o600); err != nil {
		t.Fatal(err)
	}
	daemon := exec.Command(os.Args[0])
	daemon.Env = append(os.Environ(), "HIMEM_TEST_DAEMON="+m.at(), "HIMEM_TEST_LOCK="+kind)
	out, err := daemon.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "up\n" {
		t.Fatalf("daemon said %q, %v", line, err)
	}
	return daemon
}

func TestUninstallFreesAWaitingCommand(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"fcntl", "flock"} {
		t.Run(kind, func(t *testing.T) {
			m := newMac(t, nil)
			m.install()
			daemon := startDaemon(t, m, kind)
			m.onBootout = func() { _ = daemon.Process.Signal(syscall.SIGTERM) }

			// The caller reads until the daemon goes away, then looks at what is left.
			caller := exec.Command("/bin/sh", "-c", `exec 3< "$1/run/811"; read line <&3; echo "$line"; cat <&3; echo end`, "sh", m.at())
			out, err := caller.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := caller.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = caller.Process.Kill() })
			lines := bufio.NewReader(out)
			if line, err := lines.ReadString('\n'); line != "ok 1\n" {
				t.Fatalf("caller got %q, %v", line, err)
			}

			m.uninstall()
			ended := make(chan string, 1)
			go func() { line, _ := lines.ReadString('\n'); ended <- line }()
			select {
			case line := <-ended:
				if line != "end\n" {
					t.Errorf("caller got %q", line)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("the caller still waits")
			}
			_ = caller.Wait()
		})
	}
}

func TestUninstallKeepsTheFilesOfALiveDaemon(t *testing.T) {
	defer func(d time.Duration) { stopTimeout = d }(stopTimeout)
	stopTimeout = 100 * time.Millisecond
	m := newMac(t, nil)
	m.install()
	startDaemon(t, m, "fcntl")
	if err := m.Uninstall(); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("uninstall gave %v", err)
	}
	for _, name := range []string{"queue", "bell", "daemon.lock", "run/811", "bin/cargo"} {
		if _, err := os.Lstat(m.at(name)); err != nil {
			t.Error(err)
		}
	}
}

func TestUninstallStopsWhenItCannotAskForTheDaemon(t *testing.T) {
	t.Parallel()
	for name, harm := range map[string]func(*mac) error{
		"unreadable": func(m *mac) error { startDaemon(m.t, m, "fcntl"); return os.Chmod(m.at("daemon.lock"), 0) },
		"a pipe":     func(m *mac) error { return os.Rename(m.at("bell"), m.at("daemon.lock")) },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, nil)
			m.install()
			if err := harm(m); err != nil {
				t.Fatal(err)
			}
			if err := m.Uninstall(); err == nil || !strings.Contains(err.Error(), "daemon.lock") || !strings.Contains(err.Error(), "Run `himem uninstall` again") {
				t.Errorf("uninstall gave %v", err)
			}
			for _, name := range []string{"queue", "daemon.lock", "bin/himem"} {
				if !exists(m.at(name)) {
					t.Errorf("%s is gone", name)
				}
			}
		})
	}
}
