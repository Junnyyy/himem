package mac

import (
	"os"

	"golang.org/x/sys/unix"
)

// Trees remembers ownership across successive samples by one event loop.
type Trees struct {
	previous map[int]member
}

type member struct {
	id, root ID
}

// Snapshot assigns each visible process to its nearest requested root.
// Counters are per process so workers that exit cannot hide other workers' progress.
func (t *Trees) Snapshot(roots []ID) (map[ID][]Usage, error) {
	// A PID reused after the parent table was read must not inherit the old
	// parent. ri_proc_start_abstime uses this same Mach clock.
	cutoff, _, _ := call(machAbsoluteTime, 0, 0, 0, 0, 0, 0)
	ps, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Geteuid())
	if err != nil {
		return nil, err
	}
	children, parents := make(map[int][]int), make(map[int]int, len(ps))
	wanted := make(map[int]ID, len(roots))
	for _, root := range roots {
		wanted[root.PID] = root
	}
	var queue []member
	for _, p := range ps {
		pid, parent := int(p.Proc.P_pid), int(p.Eproc.Ppid)
		children[parent] = append(children[parent], pid)
		parents[pid] = parent
		if root, ok := wanted[pid]; ok {
			queue = append(queue, member{root, root})
		} else if parent == 1 {
			if old, ok := t.previous[pid]; ok && wanted[old.root.PID] == old.root {
				queue = append(queue, old)
			}
		}
	}

	// Seed every root before visiting any children, including nested roots.
	seeds := len(queue)
	samples := make(map[ID][]Usage, len(roots))
	next := make(map[int]member, len(t.previous))
	for i := 0; i < len(queue); i++ {
		m := queue[i]
		pid := m.id.PID
		if _, seen := next[pid]; seen {
			continue
		}
		u, err := ReadUsage(pid)
		if err != nil || u.Start >= uint64(cutoff) || (i < seeds && m.id != u.ID) {
			continue
		}
		u.Parent = parents[pid]
		next[pid] = member{u.ID, m.root}
		samples[m.root] = append(samples[m.root], u)
		for _, child := range children[pid] {
			queue = append(queue, member{ID{PID: child}, m.root})
		}
	}
	t.previous = next
	return samples, nil
}
