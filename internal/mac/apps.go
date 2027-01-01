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

// App is what one app of this user holds, its helpers included.
type App struct {
	Name      string
	Footprint sched.Bytes
}

type Apps struct {
	Largest []App // largest first
	Unread  int   // processes of this user whose memory could not be read
}

// ReadApps adds up the memory of this user's apps, without the excluded processes and their
// descendants.
func ReadApps(exclude []ID) (Apps, error) {
	ps, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Geteuid())
	if err != nil {
		return Apps{}, err
	}
	names := make(map[int]string)
	all := make([]process, 0, len(ps))
	for _, p := range ps {
		pid := int(p.Proc.P_pid)
		u, err := ReadUsage(pid)
		if errors.Is(err, unix.ESRCH) {
			continue
		}
		owner := responsible(pid)
		name, seen := names[owner]
		if !seen {
			name = appName(executable(owner))
			names[owner] = name
		}
		all = append(all, process{ID{pid, u.Start}, int(p.Eproc.Ppid), name, u.Footprint, err != nil})
	}
	return sum(all, exclude), nil
}

type process struct {
	ID
	parent    int
	app       string // "" outside every app
	footprint sched.Bytes
	unread    bool
}

func sum(all []process, exclude []ID) Apps {
	children := make(map[int][]int)
	byPID := make(map[int]ID)
	for _, p := range all {
		children[p.parent] = append(children[p.parent], p.PID)
		byPID[p.PID] = p.ID
	}
	var queue []int
	for _, id := range exclude {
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
	totals := make(map[string]sched.Bytes)
	for _, p := range all {
		switch {
		case excluded[p.PID]:
		case p.unread:
			apps.Unread++
		case p.app != "":
			totals[p.app] += p.footprint
		}
	}
	for name, footprint := range totals {
		apps.Largest = append(apps.Largest, App{name, footprint})
	}
	slices.SortFunc(apps.Largest, func(a, b App) int {
		return cmp.Or(cmp.Compare(b.Footprint, a.Footprint), cmp.Compare(a.Name, b.Name))
	})
	return apps
}

// appName is the outermost app bundle around an executable. The parts of macOS that live in
// bundles, such as the Dock and widget renderers, are nothing a person can quit.
func appName(path string) string {
	bundle, _, inside := strings.Cut(path, ".app/")
	if !inside || strings.HasPrefix(path, "/System/Library/") {
		return ""
	}
	return bundle[strings.LastIndex(bundle, "/")+1:]
}

func executable(pid int) string {
	var path [4 * unix.PathMax]byte // PROC_PIDPATHINFO_MAXSIZE
	n, _, _ := call(procPIDPath, uintptr(pid), uintptr(unsafe.Pointer(&path[0])), unsafe.Sizeof(path), 0, 0, 0)
	if int32(n) <= 0 {
		return ""
	}
	return string(path[:int32(n)])
}

// The function is private, so himem looks it up when it runs: an import of a symbol that a
// later macOS dropped would stop himem from starting at all.
var responsibility = sync.OnceValue(func() uintptr {
	const defaultHandles = ^uintptr(1) // RTLD_DEFAULT, -2
	name := []byte("responsibility_get_pid_responsible_for_pid\x00")
	fn, _, _ := call(dlsym, defaultHandles, uintptr(unsafe.Pointer(&name[0])), 0, 0, 0, 0)
	return fn
})

// responsible is the process that macOS holds to account for pid: the app behind a helper, and
// behind a service that launchd started for it, such as a web page's process.
func responsible(pid int) int {
	if fn := responsibility(); fn != 0 {
		if owner, _, _ := call(fn, uintptr(pid), 0, 0, 0, 0, 0); int32(owner) > 0 {
			return int(int32(owner))
		}
	}
	return pid
}
