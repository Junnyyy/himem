package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
)

// A shell redirection opens the FIFO before launch. A posix_spawn file
// action opens it while the child is in transit.
const spawnHelper = `
#include <fcntl.h>
#include <libproc.h>
#include <poll.h>
#include <pthread.h>
#include <spawn.h>
#include <stdio.h>
#include <sys/wait.h>
#include <unistd.h>

extern char **environ;

static void *release(void *fifo) {
    pid_t child;
    for (int i = 0; i < 2000; i++) {
        if (proc_listpids(PROC_PPID_ONLY, getpid(), &child, sizeof child) == sizeof child) {
            printf("%d\n", child);
            fflush(stdout);
            break;
        }
        usleep(1000);
    }
    struct pollfd input = {STDIN_FILENO, POLLIN, 0};
    int ready = poll(&input, 1, 5000);
    int fd = open(fifo, O_RDWR);
    return ready > 0 && fd >= 0 ? NULL : "deadline";
}

int main(void) {
    posix_spawn_file_actions_t actions;
    pthread_t thread;
    pid_t pid;
    char *args[] = {"true", NULL};
    if (posix_spawn_file_actions_init(&actions) ||
        posix_spawn_file_actions_addopen(&actions, 0, "fifo", O_RDONLY, 0) ||
        pthread_create(&thread, NULL, release, "fifo") ||
        posix_spawn(&pid, "/usr/bin/true", &actions, NULL, args, environ))
        return 1;
    void *result;
    int status;
    if (pthread_join(thread, &result) || waitpid(pid, &status, 0) != pid || status)
        return 2;
    if (result) {
        fprintf(stderr, "launch had to be released at the deadline\n");
        return 3;
    }
}
`

func holdLaunch(t *testing.T) (parent, child int) {
	t.Helper()
	dir := t.TempDir()
	cc := exec.Command("/usr/bin/cc", "-x", "c", "-", "-o", dir+"/codex")
	cc.Stdin = strings.NewReader(spawnHelper)
	cc.Stderr = os.Stderr
	must(t, cc.Run())
	must(t, unix.Mkfifo(dir+"/fifo", 0600))
	cmd := exec.Command(dir + "/codex")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	must(t, cmd.Start())
	t.Cleanup(func() {
		in.Close()
		must(t, cmd.Wait())
	})
	_, err = fmt.Fscanln(out, &child)
	must(t, err)
	return cmd.Process.Pid, child
}

func TestReadsDuringLaunch(t *testing.T) {
	parent, child := holdLaunch(t)
	p, err := mac.ReadProcess(parent)
	must(t, err)
	if p.Parent != os.Getpid() {
		t.Fatalf("parent %d, want %d", p.Parent, os.Getpid())
	}
	_, _ = mac.ReadProcess(child) // it can fail, but must not wait
	if got := outerAgent(child, os.Getpid()); got != parent {
		t.Errorf("session agent %d, want %d", got, parent)
	}
	got, err := new(mac.Trees).Snapshot([]mac.ID{p.ID})
	must(t, err)
	if len(got[p.ID]) == 0 || got[p.ID][0].ID != p.ID {
		t.Error("missing root")
	}
	_, err = mac.ReadApps(nil)
	must(t, err)
}

func unrelatedLaunch(l *lab) {
	_, release := l.block()
	holdLaunch(l.t)
	c := l.cmd("make", "test")
	l.output(c, "log")
	l.launch(c)
	eventually(l.t, "queue notice or fallback", func() bool {
		return strings.Contains(l.read("log"), "NOT STARTED") || strings.Contains(l.read("ran"), "test")
	})
	release()
	must(l.t, c.Wait())
	log := l.read("log")
	if strings.Contains(log, "without scheduling") || !strings.Contains(log, "himem: starting") || l.read("ran") != "block\ntest\n" {
		l.t.Fatal(log, l.read("ran"))
	}
}

func stoppedDaemon(l *lab) {
	must(l.t, l.daemon.Process.Signal(unix.SIGSTOP))
	defer l.daemon.Process.Signal(unix.SIGCONT)
	c := l.cmd("make", "test")
	l.output(c, "log")
	l.launch(c)
	timer := time.AfterFunc(6*time.Second, func() { c.Process.Kill() })
	defer timer.Stop()
	must(l.t, c.Wait())
	if !strings.Contains(l.read("log"), "without scheduling") || l.read("ran") != "test\n" {
		l.t.Fatal(l.read("log"), l.read("ran"))
	}
}
