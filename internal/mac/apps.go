package mac

import (
	"cmp"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/sched"
)

type App struct {
	Name      string
	Footprint sched.Bytes
}

type Apps struct {
	Largest         []App
	UnreadProcesses int
}

func ReadApps(excludedTrees []ID) (Apps, error) {
	uid := os.Geteuid()
	pids, err := listPIDs(procUIDOnly, uid, nil)
	if err != nil {
		return Apps{}, err
	}
	names := make(map[int]string)
	all := make([]process, 0, len(pids))
	for _, p := range pids {
		pid := int(p)
		info, infoErr := ReadProcessInfo(pid)
		if infoErr == nil && info.UID != uid {
			continue
		}
		u, err := ReadUsage(pid)
		if errors.Is(err, unix.ESRCH) {
			continue
		}
		if infoErr != nil || err != nil {
			all = append(all, process{ID: ID{pid, u.Start}, parent: info.Parent, unread: true})
			continue
		}
		owner := responsible(pid)
		name, seen := names[owner]
		if !seen {
			name = appName(executable(owner))
			names[owner] = name
		}
		all = append(all, process{u.ID, info.Parent, name, u.Footprint, false})
	}
	return sum(all, excludedTrees), nil
}

type process struct {
	ID
	parent    int
	app       string
	footprint sched.Bytes
	unread    bool
}

func sum(all []process, excludedTrees []ID) Apps {
	children := make(map[int][]int)
	byPID := make(map[int]ID)
	for _, p := range all {
		children[p.parent] = append(children[p.parent], p.PID)
		byPID[p.PID] = p.ID
	}
	var queue []int
	for _, id := range excludedTrees {
		if byPID[id.PID] == id {
			queue = append(queue, id.PID)
		}
	}
	excluded := make(map[int]bool)
	for i := 0; i < len(queue); i++ {
		if pid := queue[i]; !excluded[pid] {
			excluded[pid] = true
			queue = append(queue, children[pid]...)
		}
	}

	var apps Apps
	considered := 0
	totals := make(map[string]sched.Bytes)
	for _, p := range all {
		if excluded[p.PID] {
			continue
		}
		considered++
		switch {
		case p.unread:
			apps.UnreadProcesses++
		case p.app != "":
			totals[p.app] += p.footprint
		}
	}
	if apps.UnreadProcesses > considered/2 {
		return apps
	}
	for name, footprint := range totals {
		apps.Largest = append(apps.Largest, App{name, footprint})
	}
	slices.SortFunc(apps.Largest, func(a, b App) int {
		return cmp.Or(cmp.Compare(b.Footprint, a.Footprint), cmp.Compare(a.Name, b.Name))
	})
	return apps
}

// Most bundles in /System/Library, such as the Dock, are parts of macOS that nobody can quit.
func appName(path string) string {
	bundle, _, inside := strings.Cut(path, ".app/")
	if !inside || strings.HasPrefix(path, "/System/Library/") {
		return ""
	}
	return bundle[strings.LastIndex(bundle, "/")+1:]
}

func executable(pid int) string {
	const procPIDPathInfoMaxSize = 4 * unix.PathMax
	var path [procPIDPathInfoMaxSize]byte
	n, _, _ := call(procPIDPath, uintptr(pid), uintptr(unsafe.Pointer(&path[0])), unsafe.Sizeof(path), 0, 0, 0)
	if int32(n) <= 0 {
		return ""
	}
	return string(path[:int32(n)])
}

// Private to macOS, so looked up at run time: an import of a missing symbol would stop himem from starting.
var responsibility = sync.OnceValue(func() uintptr {
	const rtldDefault = ^uintptr(1)
	name := []byte("responsibility_get_pid_responsible_for_pid\x00")
	fn, _, _ := call(dlsym, rtldDefault, uintptr(unsafe.Pointer(&name[0])), 0, 0, 0, 0)
	return fn
})

// macOS holds an app to account for its helpers and for services that launchd starts for it, such as a web page's process.
func responsible(pid int) int {
	if fn := responsibility(); fn != 0 {
		if owner, _, _ := call(fn, uintptr(pid), 0, 0, 0, 0, 0); int32(owner) > 0 {
			return int(int32(owner))
		}
	}
	return pid
}
