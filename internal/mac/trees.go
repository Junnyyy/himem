package mac

import "os"

type Trees struct {
	previous map[int]member
}

type member struct {
	id, root ID
}

func (t *Trees) Snapshot(roots []ID) (map[ID][]Usage, error) {
	// ri_proc_start_abstime uses this same Mach clock. A reused PID
	// must not inherit a parent we saw before the new process started.
	cutoff, _, _ := call(machAbsoluteTime, 0, 0, 0, 0, 0, 0)
	uid := os.Geteuid()
	wanted := make(map[int]ID, len(roots))
	var queue []member
	for _, root := range roots {
		wanted[root.PID] = root
		queue = append(queue, member{root, root})
	}
	samples := make(map[ID][]Usage, len(roots))
	next := make(map[int]member, len(t.previous))
	var pids []int32
	walk := func(queue []member) error {
		for i := 0; i < len(queue); i++ {
			m := queue[i]
			pid := m.id.PID
			if _, seen := next[pid]; seen {
				continue
			}
			info, err := ReadProcessInfo(pid)
			if err != nil || info.UID != uid {
				continue
			}
			u, err := ReadUsage(pid)
			if known := m.id.Start != 0; err != nil || u.Start >= uint64(cutoff) || known && m.id != u.ID {
				continue
			}
			u.Parent = info.Parent
			next[pid] = member{u.ID, m.root}
			samples[m.root] = append(samples[m.root], u)
			if pids, err = listPIDs(procPPIDOnly, pid, pids); err != nil {
				return err
			}
			for _, child := range pids {
				queue = append(queue, member{ID{PID: int(child)}, m.root})
			}
		}
		return nil
	}
	if err := walk(queue); err != nil {
		return nil, err
	}

	// Ask launchd last. It adopts a process whose parent ended during the walk.
	pids, err := listPIDs(procPPIDOnly, launchd, pids)
	if err != nil {
		return nil, err
	}
	var adopted []member
	for _, child := range pids {
		pid := int(child)
		if _, root := wanted[pid]; root {
			continue
		}
		if old, ok := t.previous[pid]; ok && wanted[old.root.PID] == old.root {
			adopted = append(adopted, old)
		}
	}
	if err := walk(adopted); err != nil {
		return nil, err
	}
	t.previous = next
	return samples, nil
}
