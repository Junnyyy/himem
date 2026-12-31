package caller

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestSkipEveryAlias(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"self", "real"} {
		if err := os.Mkdir(dir+"/"+name, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir+"/"+name+"/cargo", nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(dir+"/self/cargo", dir+"/himem"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"/self", dir+"/alias"); err != nil {
		t.Fatal(err)
	}
	if got := realTool(dir+"/himem", "cargo", dir+"/self:"+dir+"/alias:"+dir+"/real"); got != dir+"/real/cargo" {
		t.Fatal(got)
	}
	// Another himem, whose shims hold its whole path.
	if err := errors.Join(os.Mkdir(dir+"/other", 0700), os.WriteFile(dir+"/other/himem", nil, 0700), os.Symlink(dir+"/other/himem", dir+"/other/cargo")); err != nil {
		t.Fatal(err)
	}
	if got := realTool(dir+"/himem", "cargo", dir+"/other:"+dir+"/real"); got != dir+"/real/cargo" {
		t.Error(got)
	}
}

func TestInstallPathLeavesTheCurrentFolderOut(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("cargo", nil, 0700); err != nil {
		t.Fatal(err)
	}
	if got := realTool("/bin/ls", "cargo", installPath(t.TempDir(), "/bin")); got != "" {
		t.Errorf("without a saved PATH, found %s", got)
	}
}

func TestMerged(t *testing.T) {
	p := make([]int, 2)
	if err := unix.Pipe(p); err != nil {
		t.Fatal(err)
	}
	s, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, fd := range []int{p[0], p[1], s[0], s[1]} {
		defer unix.Close(fd)
		dup, err := unix.Dup(fd)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(dup)
		if !merged(fd, dup) {
			t.Fatalf("fd %d", fd)
		}
	}
	if merged(s[0], s[1]) || merged(p[1], s[1]) || merged(int(f.Fd()), int(f.Fd())) {
		t.Fatal("suppressed separate streams or file")
	}
}

func TestBlockingReadEndsAtWriterDeath(t *testing.T) {
	path := t.TempDir() + "/reply"
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	w, err := unix.Open(path, unix.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.SetNonblock(r, false); err != nil {
		t.Fatal(err)
	}
	unix.Write(w, []byte("ok 1\nsay queued\n"))
	got := make(chan string, 1)
	result := make(chan answer)
	go func() { result <- listen(r, func(s string) { got <- s }, time.Minute) }()
	if <-got != "queued" {
		t.Fatal("missing queue line")
	}
	unix.Close(w)
	select {
	case got := <-result:
		if got != ended {
			t.Fatal("EOF gave", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missed EOF")
	}
}

func TestTheStartLineWaitsForAFullPipe(t *testing.T) {
	const line = "himem: starting"
	for _, reads := range []bool{true, false} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		fd := int(w.Fd())
		if err := unix.SetNonblock(fd, true); err != nil {
			t.Fatal(err)
		}
		full := 0
		for {
			n, err := unix.Write(fd, make([]byte, 512))
			if err != nil {
				break
			}
			full += n
		}
		_ = unix.SetNonblock(fd, false)
		got := make(chan string, 1)
		if reads {
			go func() {
				time.Sleep(100 * time.Millisecond)
				text := make([]byte, full+len(line)+1)
				_, _ = io.ReadFull(r, text)
				got <- string(text[full:])
			}()
		}
		start := time.Now()
		writeLine(fd, line, 300*time.Millisecond)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("a command waited %v for a reader", d)
		}
		if reads {
			if text := <-got; text != line+"\n" {
				t.Errorf("the reader got %q", text)
			}
		}
		_, _ = r.Close(), w.Close()
	}
}

func TestALineIsWrittenInFullBeforeTheCommandExits(t *testing.T) {
	const pipeBuf = 512 // poll on macOS calls a pipe writable with this much room, and a longer write then blocks
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	fd := int(w.Fd())
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := unix.Write(fd, make([]byte, pipeBuf)); err != nil {
			break
		}
	}
	_ = unix.SetNonblock(fd, false)
	if _, err := io.ReadFull(r, make([]byte, pipeBuf)); err != nil {
		t.Fatal(err)
	}
	const slow = 200 * time.Millisecond
	start := time.Now()
	time.AfterFunc(slow, func() { _, _ = io.Copy(io.Discard, r) })
	writeLine(fd, strings.Repeat("x", 4*pipeBuf), 5*time.Second)
	if d := time.Since(start); d < slow {
		t.Errorf("gave up after %v on a line that took %v to write", d, slow)
	}
}
