package caller

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	interruptedCaller = "HIMEM_TEST_INTERRUPTED_CALLER"
	processorToSignal = "GOMAXPROCS=3"
)

func init() {
	if os.Getenv(interruptedCaller) != "" {
		// macOS gives the signal of a process to the first thread that accepts it, here the main thread.
		runtime.LockOSThread()
	}
}

func TestMain(m *testing.M) {
	if root := os.Getenv(interruptedCaller); root != "" {
		if err := ringWhileInterrupted(root); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func ringWhileInterrupted(root string) error {
	reply := root + "/run/" + strconv.Itoa(os.Getpid())
	if err := unix.Mkfifo(reply, 0600); err != nil {
		return err
	}
	daemon, err := os.OpenFile(reply, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	go func() {
		for {
			_ = unix.Kill(os.Getpid(), unix.SIGURG) // Go sends itself this signal, too
			time.Sleep(20 * time.Microsecond)
		}
	}()
	const enough = 20
	interrupted := 0
	for end := time.Now().Add(20 * time.Second); interrupted < enough; {
		if time.Now().After(end) {
			return fmt.Errorf("macOS interrupted %d opens of the bell, and the test needs %d", interrupted, enough)
		}
		bell, err := unix.Open(root+"/bell", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err == unix.EINTR {
			interrupted++
		} else if err != nil {
			return err
		} else {
			unix.Close(bell)
		}
		if _, err := daemon.WriteString(Greeting); err != nil {
			return err
		}
		fd := ring(root, "dev.himem.lab.none")
		if fd < 0 {
			return errors.New("the caller gave up on a live daemon")
		}
		unix.Close(fd)
	}
	return nil
}

func TestAnInterruptedCallerStillRings(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(root+"/run", 0700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(root+"/bell", 0600); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Create(root + "/daemon.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	// macOS interrupts a non-blocking open of a FIFO only while something else opens the same FIFO.
	const readers = 4
	if runtime.GOMAXPROCS(0) < readers {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(readers))
	}
	stop := make(chan struct{})
	defer close(stop)
	for range readers {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if fd, err := unix.Open(root+"/bell", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0); err == nil {
					unix.Close(fd)
				}
			}
		}()
	}
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), interruptedCaller+"="+root, processorToSignal)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
