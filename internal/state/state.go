// Package state is the file the daemon publishes and every reader shares.
package state

import (
	"runtime/debug"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/sched"
)

const Version = 1

type State struct {
	Version   int
	Updated   time.Time
	Machine   sched.Machine
	Turns     sched.Turns
	Pressure  uint32      // mac.PressureNormal and up
	Thermal   uint64      // mac.ThermalNominal and up
	ForAgents sched.Bytes // room left after the floor and what running jobs have yet to use
	Jobs      []Job
	Recent    []Past // the last 20 to finish or to give up waiting, newest first
}

// Past is a command that is no longer scheduled. Started is zero if it never ran.
type Past struct {
	PID         int
	Command     string
	Folder      string
	Agent       string
	Submitted   time.Time
	Started     time.Time
	Ended       time.Time
	Peak        sched.Bytes
	Exit        int // exit code, 128 plus the signal, or -1 when it is not known
	Unscheduled bool
}

// Build is the version of this himem.
var Build = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
})

// ToldToEnd reports whether an exit status is that of a program that got SIGHUP, SIGINT, or SIGTERM.
func ToldToEnd(exit int) bool {
	const bySignal = 128
	return exit == bySignal+int(unix.SIGHUP) || exit == bySignal+int(unix.SIGINT) || exit == bySignal+int(unix.SIGTERM)
}

// Run is one line of runs.jsonl: a command that ended, or that was stopped while it waited.
// `himem report` shows it, and nothing decides by it.
type Run struct {
	Build           string // of the daemon, which can be older than the himem that reads this
	Submitted       time.Time
	Agent           string
	Command, Family string
	First           bool // himem had not seen it before
	Estimate        sched.Estimate
	sched.Run
	Wait                    time.Duration
	Reason                  sched.Reason // why it last waited, empty if it did not
	Stopped                 bool         // while it waited, so it never ran
	Copy                    bool         // the same command of the same session was waiting already
	Exit                    int
	Concurrent              bool
	Pressure                uint32
	Thermal                 uint64
	Free, LowestFree        sched.Bytes // when himem first saw it run, and the least since
	SwapOut                 sched.Bytes // written to swap by the whole Mac since then
	Slowed                  bool
	Incomplete, Unscheduled bool
}

// Job is a sched.Job with what a person or an agent needs to recognise it.
type Job struct {
	sched.Job
	ProcessStart uint64    // with PID, identifies the process
	Place        time.Time // its turn counts from here, which for a retry is before Submitted
	Command      string    // already safe to print
	Folder       string
	Agent        string
	Cores        float64 // used recently
	Slowed       bool    // ready to run, but other work holds the processor
	Decision     sched.Decision
}

// Unscheduled reports that himem did not admit a running job, and so expects nothing of it.
func (j Job) Unscheduled() bool {
	return !j.Waiting() && j.Estimate.Memory == 0 && !j.Decision.Start
}

// The daemon writes at least every 30 s while it has a job, and not at all without one. An older
// state means that it had nothing to do, that it stopped, or that the Mac was asleep. In each
// case the figures no longer describe the present.
const StaleAfter = 90 * time.Second

const SampledAtRest = 30 * time.Second

func (s State) Stale(now time.Time) bool { return now.Sub(s.Updated) > StaleAfter }
