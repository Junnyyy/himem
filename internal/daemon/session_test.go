package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Junnyyy/himem/internal/mac"
)

func TestAgentThroughShell(t *testing.T) {
	if os.Getenv("HIMEM_AGENT_TEST") == "1" {
		c := exec.Command("/bin/sh", "-c", "echo $$; read line")
		if filepath.Base(os.Args[0]) == "codex" {
			c = exec.Command("./claude", "-test.run=^TestAgentThroughShell$")
		}
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		must(t, c.Run())
		return
	}
	t.Parallel()
	dir := t.TempDir()
	// Native executables have their own kernel command names.
	binary, err := os.ReadFile(os.Args[0])
	must(t, err)
	for _, name := range []string{"codex", "claude"} {
		must(t, os.WriteFile(dir+"/"+name, binary, 0700))
	}
	c := exec.CommandContext(t.Context(), dir+"/codex", "-test.run=^TestAgentThroughShell$")
	c.Env = []string{"HIMEM_AGENT_TEST=1", "GORACE=atexit_sleep_ms=0"}
	c.Dir = dir
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	must(t, err)
	out, err := c.StdoutPipe()
	must(t, err)
	must(t, c.Start())
	defer c.Wait()
	defer in.Close()
	var shell int
	_, err = fmt.Fscanln(out, &shell)
	must(t, err)
	if got := outerAgent(shell, os.Getpid()); got != c.Process.Pid {
		t.Fatalf("agent %d, want %d", got, c.Process.Pid)
	}
	p, err := mac.ReadProcess(shell)
	must(t, err)
	t.Logf("shell %d, nested agent %d, outer test agent %d, full session %s", shell, p.Parent, c.Process.Pid, session(p))
}
