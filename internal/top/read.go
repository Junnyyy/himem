// Package top shows what himem is doing: as text for agents, as JSON for programs, and as a
// dashboard for the person. It only reads the files of the daemon, so it works where nothing else
// is allowed.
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

// The daemon writes at least every 30 s while it has a job, and not at all without one. An older
// state means that it had nothing to do, that it stopped, or that the Mac was asleep. In each
// case the figures no longer describe the present.
const staleAfter = 90 * time.Second

// These two are ordinary answers. Every other error means that there is no answer.
var (
	errAbsent = errors.New("himem is not set up for this user: ~/.himem does not exist. Commands start at once, without a queue.")
	errUnused = errors.New("himem has not scheduled a command yet. It starts by itself with the first heavy command of an agent.")
)

func ordinary(err error) bool { return err == errAbsent || err == errUnused }

func stale(s state.State, now time.Time) bool { return now.Sub(s.Updated) > staleAfter }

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

// parse is the boundary: what it returns is safe to draw and to divide by. Only the folders are
// as the daemon wrote them, because place compares them with real ones.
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

// view is the state as a person or an agent should read it.
type view struct {
	state.State
	ended int // jobs that a stale state holds, and whose own process has ended since
}

// see leaves the jobs of a stale state out when their own process has ended. It counts them,
// because a job can outlive that process.
func see(s state.State, now time.Time) view {
	if !stale(s, now) {
		return view{State: s}
	}
	all := len(s.Jobs)
	s.Jobs = slices.DeleteFunc(slices.Clone(s.Jobs), func(j state.Job) bool {
		u, err := mac.ReadUsage(j.PID)
		return err != nil || u.Start != j.ProcessStart
	})
	return view{s, all - len(s.Jobs)}
}

// observe is one look at state.json.
func observe(dir string) (state.State, error) {
	data, err := load(dir)
	if err != nil {
		return state.State{}, err
	}
	return parse(data)
}

// split puts the waiting jobs in queue order. The state holds them in order of arrival, but
// sessions take turns.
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
	if j.Decision.Position == 0 && !j.Decision.Start { // no decision yet
		return math.MaxInt
	}
	return j.Decision.Position
}

// unscheduled reports that himem did not admit a running job, and so expects nothing of it.
func unscheduled(j state.Job) bool { return j.Estimate == sched.Estimate{} }

type pace string

const (
	working   pace = "working"
	slow      pace = "slow" // ready to run, but other work holds the processor
	idle      pace = "idle"
	elsewhere pace = "elsewhere" // a process that himem did not start does the work, such as Docker's
)

// paceOf uses the daemon's own window of 15 s. since is when an idle job last made progress.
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

// expected is memory that running jobs have yet to take. The daemon publishes only the room that
// is left after it, so this is the difference from the room of a Mac without jobs.
func expected(s state.State) sched.Bytes {
	return max(0, sched.Room(sched.Snapshot{Machine: s.Machine})-s.ForAgents)
}
