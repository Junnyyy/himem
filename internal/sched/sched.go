// Package sched decides which waiting commands may start. It is pure: no clock and no I/O.
package sched

import "time"

type Bytes int64

const (
	MiB Bytes = 1 << 20
	GiB Bytes = 1 << 30
)

// Machine is one reading of the whole Mac, including load himem did not start.
type Machine struct {
	CPUs        int
	RAM         Bytes
	Free        Bytes // free pages plus half of the file cache
	MemoryShort bool
	Hot         bool
}

// Estimate is what a command is expected to need. Duration is zero until a clean run has been seen.
// A job that himem did not admit has a zero Estimate, so it reserves nothing.
type Estimate struct {
	Memory   Bytes
	Cores    float64
	Duration time.Duration
}

// Run is one finished command.
type Run struct {
	Peak      Bytes // highest footprint of its process tree
	Elsewhere Bytes // fall in free memory during the run that no job explains
	Cores     float64
	Duration  time.Duration
	Clean     bool // exited with status 0
}

// Record is what himem remembers about one command, or about one family of commands.
type Record struct {
	Runs   []Run     // the last five clean runs, oldest first
	High   Bytes     // highest peak in 30 days, failed runs included
	HighAt time.Time // when a run last came close to it
}

// Job is a command that is waiting, when Started is zero, or running.
type Job struct {
	PID        int
	Submitted  time.Time
	Started    time.Time
	Estimate   Estimate
	High       Bytes     // Record.Highest of the command
	Footprint  Bytes     // memory its process tree holds now
	GrewAt     time.Time // when its peak last grew by 5 %
	Demand     float64   // cores its tree used or waited for, averaged over the last 15 s
	ProgressAt time.Time // when its tree last kept a tenth of a core busy or waiting, or paged in 1 MB/s
}

func (j Job) Waiting() bool { return j.Started.IsZero() }

// Snapshot is the only input to Decide. Jobs are in order of Submitted, then PID.
type Snapshot struct {
	Now     time.Time
	Machine Machine
	Jobs    []Job
}

type Reason string

const (
	Fits    Reason = "fits"
	Alone   Reason = "alone"   // no running job makes progress, so waiting would not help
	Settled Reason = "settled" // running jobs make progress, but waiting for them would not help
	Small   Reason = "small"
	Early   Reason = "early" // passes a blocked head without delaying it

	NeedsMemory Reason = "memory" // held by running jobs
	NeedsApps   Reason = "apps"   // memory held by the person's apps
	NeedsCores  Reason = "cores"
	TooHot      Reason = "hot"
	MemoryShort Reason = "short"
	Behind      Reason = "behind"
)

// Decision is the verdict on one waiting job. Position is zero when it starts.
// Wait is zero when the start cannot be predicted.
type Decision struct {
	PID      int
	Start    bool
	Reason   Reason
	Position int
	Wait     time.Duration
}
