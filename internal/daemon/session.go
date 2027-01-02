package daemon

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
)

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
	return strconv.Itoa(root)
}

func outerAgent(pid, until int) int {
	root := 0
	for pid > 1 && pid != until {
		info, err := mac.ReadProcessInfo(pid)
		if err != nil {
			break
		}
		name := info.Name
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
		pid = info.Parent
	}
	return root
}
