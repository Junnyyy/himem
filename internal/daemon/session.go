package daemon

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
)

// A subagent may start its own shell or process session. Walk past both
// to the outermost agent. Environment markers alone cannot distinguish
// the agent from each of its descendants.
func session(p mac.Process) string {
	root := outerAgent(p.Parent, 1)
	if root == 0 {
		root, _ = unix.Getsid(p.PID)
		if root <= 0 {
			root = p.PID
		}
	}
	if u, err := mac.ReadUsage(root); err == nil {
		return fmt.Sprintf("%d/%d", root, u.Start)
	}
	// A session can outlive its leader.
	return strconv.Itoa(root)
}

func outerAgent(pid, until int) int {
	root := 0
	for pid > 1 && pid != until {
		info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil || int(info.Proc.P_pid) != pid {
			break
		}
		name := unix.ByteSliceToString(info.Proc.P_comm[:])
		if name == "node" || name == "bun" {
			if p, err := mac.ReadProcess(pid); err == nil && len(p.Argv) > 1 {
				name = strings.TrimSuffix(filepath.Base(p.Argv[1]), ".js")
				if name == "cli" && strings.Contains(p.Argv[1], "/@anthropic-ai/claude-code/") {
					name = "claude"
				}
			}
		}
		switch name {
		case "codex", "claude", "opencode", "cursor-agent":
			root = pid
		}
		pid = int(info.Eproc.Ppid)
	}
	return root
}
