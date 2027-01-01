package top

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

var (
	errAbsent = errors.New("himem is not set up for this user: ~/.himem does not exist. Commands start at once, without a queue.")
	errUnused = errors.New("himem has not scheduled a command yet. It starts by itself with the first heavy command of an agent.")
)

func ordinary(err error) bool { return err == errAbsent || err == errUnused }

func load(dir string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			// The system's own words, such as those for EACCES, make Codex report a blocked command.
			return nil, errors.New("~/.himem/state.json exists but cannot be read. `himem doctor` checks the installation.")
		}
		return data, nil
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, errAbsent
	}
	return nil, errUnused
}

func parse(data []byte) (state.State, error) {
	var s state.State
	var format struct{ Version int }
	damaged := errors.New("~/.himem/state.json is damaged. himem replaces the file the next time it writes its state.")
	if err := json.Unmarshal(data, &format); err != nil {
		return s, damaged
	}
	if format.Version > state.Version {
		return s, errors.New("a newer himem wrote ~/.himem/state.json, and this older one cannot read it. Use ~/.himem/bin/himem instead.")
	}
	if err := json.Unmarshal(data, &s); err != nil || s.Version != state.Version || s.Machine.RAM <= 0 || s.Machine.CPUs <= 0 {
		return state.State{}, damaged
	}
	for i, j := range s.Jobs {
		s.Jobs[i].Command, s.Jobs[i].Agent = words.Name(j.Command), words.Name(j.Agent)
	}
	for i, p := range s.Recent {
		s.Recent[i].Command, s.Recent[i].Agent = words.Name(p.Command), words.Name(p.Agent)
	}
	return s, nil
}

type view struct {
	state.State
	ended int
	apps  mac.Apps // read only for a command that apps hold back
}

func see(s state.State, now time.Time) view {
	if !s.Stale(now) {
		return view{State: s}
	}
	all := len(s.Jobs)
	s.Jobs = slices.DeleteFunc(slices.Clone(s.Jobs), func(j state.Job) bool {
		u, err := mac.ReadUsage(j.PID)
		return err != nil || u.Start != j.ProcessStart
	})
	return view{State: s, ended: all - len(s.Jobs)}
}

func observe(dir string) (state.State, error) {
	data, err := load(dir)
	if err != nil {
		return state.State{}, err
	}
	return parse(data)
}

func split(jobs []state.Job) (waiting, running []state.Job) {
	for _, j := range jobs {
		if j.Waiting() {
			waiting = append(waiting, j)
		} else {
			running = append(running, j)
		}
	}
	slices.SortStableFunc(waiting, func(a, b state.Job) int { return cmp.Compare(rank(a), rank(b)) })
	return waiting, running
}

func rank(j state.Job) int {
	if j.Decision.Position == 0 && !j.Decision.Start {
		return math.MaxInt
	}
	return j.Decision.Position
}

type pace string

const (
	working   pace = "working"
	slow      pace = "slow"
	idle      pace = "idle"
	elsewhere pace = "elsewhere"
)

func paceOf(j state.Job, updated time.Time) (p pace, since time.Time) {
	since = j.Started
	if j.ProgressAt.After(since) {
		since = j.ProgressAt
	}
	switch {
	case j.Delegates:
		return elsewhere, since
	case j.Slowed:
		return slow, since
	case updated.Sub(since) >= 15*time.Second:
		return idle, since
	}
	return working, since
}

func expected(s state.State) sched.Bytes {
	return max(0, sched.Room(sched.Snapshot{Machine: s.Machine})-s.ForAgents)
}
