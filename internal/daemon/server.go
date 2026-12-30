package daemon

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

type job struct {
	state.Job
	keys                keys
	samples             samples
	children            map[int]child
	external            bool      // its work runs in a process that himem did not start
	end                 time.Time // its own process ended by then, or its leftovers last did work
	lives               bool      // it left something behind that does work
	log, logAtEnd       state.Run
	met                 bool        // the log holds a reading of the Mac
	swapOut             sched.Bytes // at that first reading
	notice, sent        time.Time
	unlocked            time.Time // when it was seen to wait no more
	queued              bool
	unscheduled, exited bool
	exit                int
}

// child is a managed command that a job started. It runs at once.
type child struct {
	mac.ID
	external bool
}

// delegate is true while the work of the job, or of a command inside it, runs elsewhere.
func (j *job) delegate() {
	j.Delegates = j.external
	for _, c := range j.children {
		j.Delegates = j.Delegates || c.external
	}
}

func (j *job) id() mac.ID { return mac.ID{PID: j.PID, Start: j.ProcessStart} }

type place struct{ Since, Left time.Time }

type server struct {
	root        string
	kq, queue   int
	jobs        map[int]*job
	replies     map[int]int
	history     history
	saveHistory bool
	log         chan state.Run
	recent      []state.Past
	machine     machine
	turns       sched.Turns
	trees       mac.Trees
	next        time.Time
}

// Run owns the event loop for the life of the daemon process.
func Run(root string, idle time.Duration) error {
	lock, err := unix.Open(root+"/daemon.lock", unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(lock)
	if err := unix.Flock(lock, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	// A concurrent fork can hold a copy of the fd until exec.
	defer unix.Flock(lock, unix.LOCK_UN)
	q, err := unix.Open(root+"/queue", unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(q)
	kq, err := unix.Kqueue()
	if err != nil {
		return err
	}
	defer unix.Close(kq)
	s := server{
		root: root, kq: kq, queue: q,
		jobs: make(map[int]*job), replies: make(map[int]int),
		history: loadHistory(root + "/history.json"),
	}
	defer func() {
		for pid := range s.replies {
			s.closeReply(pid)
		}
	}()
	s.machine.CPUs, s.machine.RAM, err = mac.Capacity()
	if err != nil {
		return err
	}
	stop, err := watchBell(kq, root+"/bell")
	if err != nil {
		return err
	}
	defer stop()
	if info, err := os.Lstat(root + "/run"); err != nil || !info.IsDir() {
		return errors.New("missing run folder")
	}
	files, err := os.ReadDir(root + "/run")
	if err != nil {
		return err
	}
	for _, f := range files {
		if pid, err := strconv.Atoi(f.Name()); err == nil && f.Type()&os.ModeNamedPipe != 0 {
			unix.Unlink(s.path(pid))
		}
	}
	s.log = make(chan state.Run, 256)
	logged := make(chan struct{})
	go func() {
		writeRuns(root+"/runs.jsonl", s.log)
		close(logged)
	}()
	defer func() { close(s.log); <-logged }()
	s.restore()
	return s.loop(idle)
}

func (s *server) loop(idle time.Duration) error {
	var events [128]unix.Kevent_t
	var deadline time.Time
	dirty := true
	rung := true
	for {
		now := time.Now()
		if rung || dirty && len(s.jobs) > 0 {
			changed, err := s.scan(now)
			if err != nil {
				return err
			}
			dirty = dirty || changed
		}
		if dirty {
			if err := s.step(now); err != nil {
				return err
			}
			deadline = s.wake(now, idle)
		}
		if len(s.jobs) == 0 && !deadline.After(now) {
			return nil
		}
		timeout := unix.NsecToTimespec(int64(max(0, time.Until(deadline))))
		n, err := unix.Kevent(s.kq, nil, events[:], &timeout)
		if err == unix.EINTR {
			dirty, rung = false, false
			continue
		}
		if err != nil {
			return err
		}
		rung, dirty = false, n == 0 && len(s.jobs) > 0
		for _, k := range events[:n] {
			if k.Filter == unix.EVFILT_USER {
				rung = true
			}
			if ev, ok := mac.ProcessEvent(k); ok && s.event(ev, time.Now()) {
				dirty = true
			}
		}
	}
}

func (s *server) wake(now time.Time, idle time.Duration) time.Time {
	if len(s.jobs) == 0 {
		return now.Add(idle)
	}
	wake := s.next
	for _, j := range s.jobs {
		if j.Waiting() {
			if _, ok := s.replies[j.PID]; !ok {
				continue
			}
			if j.notice.Before(wake) {
				wake = j.notice
			}
			if beat := j.sent.Add(30 * time.Second); beat.Before(wake) {
				wake = beat
			}
		}
	}
	return wake
}

// An open for writing sleeps until a reader rings. Darwin does not report
// new readers through EVFILT_VNODE. This goroutine owns no scheduling state.
func watchBell(kq int, path string) (func(), error) {
	var st unix.Stat_t
	if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
		return nil, errors.New("missing bell FIFO")
	}
	k := unix.Kevent_t{Ident: 1, Filter: unix.EVFILT_USER, Flags: unix.EV_ADD | unix.EV_CLEAR | unix.EV_RECEIPT}
	var receipt [1]unix.Kevent_t
	n, err := unix.Kevent(kq, []unix.Kevent_t{k}, receipt[:], &unix.Timespec{})
	if err != nil {
		return nil, err
	}
	if n != 1 || receipt[0].Flags&unix.EV_ERROR == 0 || receipt[0].Data != 0 {
		return nil, errors.New("cannot register bell")
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		trigger := []unix.Kevent_t{{Ident: 1, Filter: unix.EVFILT_USER, Fflags: unix.NOTE_TRIGGER}}
		for delay := time.Millisecond; ; {
			select {
			case <-done:
				return
			default:
			}
			before := time.Now()
			fd, err := unix.Open(path, unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if time.Since(before) > time.Millisecond {
				delay = time.Millisecond
			}
			unix.Kevent(kq, trigger, nil, nil)
			unix.Close(fd)
			// While a reader still has the bell open, coalesce the burst
			// without starving a second caller that arrived during the scan.
			time.Sleep(delay)
			delay = min(delay*2, 50*time.Millisecond)
		}
	}()
	return func() {
		close(done)
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err == nil {
			var now unix.Stat_t
			if unix.Fstat(fd, &now) == nil && now.Ino == st.Ino && now.Dev == st.Dev {
				<-stopped // it does not wake for a new bell
			}
			unix.Close(fd)
		}
	}, nil
}

func (s *server) path(pid int) string { return s.root + "/run/" + strconv.Itoa(pid) }

func (s *server) greet(pid int) bool {
	tmp := s.path(pid) + ".himem-" + strconv.Itoa(os.Getpid())
	if unix.Mkfifo(tmp, 0600) != nil {
		return false
	}
	defer unix.Unlink(tmp)
	fd, err := unix.Open(tmp, unix.O_NONBLOCK|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return false
	}
	s.replies[pid] = fd
	if !s.send(pid, caller.Greeting) || unix.Rename(tmp, s.path(pid)) != nil {
		s.closeReply(pid)
		return false
	}
	return true
}

func (s *server) send(pid int, line string) bool {
	fd, ok := s.replies[pid]
	if !ok {
		return false
	}
	n, err := unix.Write(fd, []byte(line))
	return err == nil && n == len(line)
}

func (s *server) closeReply(pid int) {
	if fd, ok := s.replies[pid]; ok {
		unix.Close(fd)
		unix.Unlink(s.path(pid))
		delete(s.replies, pid)
	}
}

// The lock, not a saved job or FIFO, proves that a caller is still waiting.
func (s *server) scan(now time.Time) (bool, error) {
	holders, err := mac.Holders(s.queue)
	if err != nil {
		return false, err
	}
	found := make(map[int]bool, len(holders))
	var members map[mac.ID]*job
	changed := false
	for _, lk := range holders {
		pid := int(lk.Pid)
		if lk.Len != 1 || pid <= 1 || lk.Start>>44 != int64(pid) {
			continue
		}
		found[pid] = true
		if _, ok := s.replies[pid]; ok {
			continue
		}
		if members == nil {
			// Remember nested callers before releasing them. The parent may exit
			// before even the first 50 ms sample.
			members = make(map[mac.ID]*job)
			if roots := s.roots(); len(roots) > 0 {
				trees, err := s.trees.Snapshot(roots)
				if err != nil {
					return false, err
				}
				for root, tree := range trees {
					for _, u := range tree {
						if u.ID != root {
							members[u.ID] = s.jobs[root.PID]
						}
					}
				}
			}
		}
		if s.arrive(pid, lk.Start&caller.ProjectMask, now, members) {
			changed = true
		}
	}
	for pid, j := range s.jobs {
		if j.Waiting() && !found[pid] {
			// It loses the lock at exec, and also when it dies. An event tells which, except when
			// the exec came before this daemon watched the process.
			if _, greeted := s.replies[pid]; greeted {
				s.closeReply(pid)
				j.unlocked = now
			} else if now.Sub(j.unlocked) >= time.Second {
				j.bypass(now)
				changed = true
			}
		}
	}
	return changed, nil
}

func (s *server) arrive(pid int, project int64, now time.Time, members map[mac.ID]*job) bool {
	p, err := mac.ReadProcess(pid, "CODEX_THREAD_ID", "CLAUDECODE", "OPENCODE", "CURSOR_AGENT")
	if err != nil || len(p.Argv) == 0 {
		return false
	}
	p.Argv[0] = caller.Name(p.Path)
	if caller.Family(p.Argv) == "" || mac.Watch(s.kq, pid) != nil {
		return false
	}
	if !s.greet(pid) {
		return false
	}
	old := s.jobs[pid]
	if old != nil && old.id() == p.ID && !old.Waiting() { // it has become another tool by exec
		old.external = old.external || caller.External(p.Argv[0])
		old.delegate()
		s.send(pid, "run\n")
		return true
	}
	if parent := members[p.ID]; parent != nil {
		if parent.children == nil {
			parent.children = make(map[int]child)
		}
		parent.children[pid] = child{p.ID, caller.External(p.Argv[0])}
		parent.delegate()
		s.send(pid, "run\n")
		return true
	}
	k := s.history.identify(project, p.Dir, p.Argv)
	j := &job{keys: k, sent: now}
	j.PID, j.ProcessStart = pid, p.Start
	j.Session = session(p)
	j.Submitted, j.Place = now, now
	if place, ok := s.history.Places[k.Folder]; ok {
		if now.Sub(place.Left) < 10*time.Minute {
			j.Place = place.Since
		}
		delete(s.history.Places, k.Folder)
		s.saveHistory = true
	}
	if old != nil && old.id() == p.ID {
		j.Submitted, j.Place = old.Submitted, old.Place
	}
	j.notice = j.Submitted.Add(time.Second)
	j.Command, j.Folder = display(p.Argv), p.Dir
	// A family may itself be a script name after a flag. Apply the same
	// display boundary to the calibration file as to queue notices.
	words := strings.Fields(j.Command)
	j.external = caller.External(words[0])
	j.delegate()
	j.log.Family = caller.Family(words)
	if j.log.Family == "" {
		j.log.Family = words[0]
	}
	for _, other := range s.jobs {
		if other.PID != pid && other.Waiting() && other.Session == j.Session && other.keys.Folder == k.Folder {
			j.log.Copy = true
		}
	}
	j.log.First = strings.HasPrefix(k.Command, "first/")
	switch {
	case p.Env["CODEX_THREAD_ID"] != "":
		j.Agent = "Codex"
	case p.Env["CLAUDECODE"] != "":
		j.Agent = "Claude Code"
	case p.Env["OPENCODE"] != "":
		j.Agent = "OpenCode"
	case p.Env["CURSOR_AGENT"] != "":
		j.Agent = "Cursor"
	default:
		j.Agent = "Shell"
	}
	j.Estimate, j.High = s.history.estimate(k, s.machine.Machine, now)
	j.log.Estimate = j.Estimate
	s.jobs[pid] = j
	return true
}

func (j *job) bypass(now time.Time) {
	j.unscheduled = true
	j.external = false
	j.delegate()
	j.Started = now
	j.Estimate = sched.Estimate{}
	j.High = 0
	j.Decision = sched.Decision{}
}
