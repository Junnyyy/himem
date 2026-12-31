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
	Free        Bytes // what the Mac can give without compressing or swapping
	MemoryShort bool
	Hot         bool // so hot that macOS stops work by itself
}

func (m Machine) Floor() Bytes { return max(GiB, m.RAM/16) }

func (m Machine) coreLimit() float64 { return 1.5 * float64(m.CPUs) }

// Estimate is what a command is expected to need. A job that himem did not admit has a
// zero Estimate, so it reserves nothing.
type Estimate struct {
	Memory   Bytes
	Most     Bytes // with all of the 30-day peak, where Memory may rest on three quarters of it
	Cores    float64
	Duration time.Duration // the usual run time, zero for a server and until a clean run has been seen
	Times    [keptRuns]time.Duration
}

// Run is one finished command.
type Run struct {
	Peak      Bytes // highest footprint of its process tree
	Elsewhere Bytes // fall in free memory during the run that no job explains
	Cores     float64
	Duration  time.Duration
	Clean     bool // exited with status 0
	Served    bool
}

// Record is what himem remembers about one command, or about one family of commands.
type Record struct {
	Runs []Run // the last five runs that were clean or served, oldest first
	// Peaks holds the highest peak in 30 days, failed runs included, and after it the ones that
	// take its place when it expires. Each is more than a tenth below the one before it.
	Peaks []Peak
}

type Peak struct {
	Bytes
	At time.Time // when a run last came close to it
}

// Job is a command that is waiting, when Started is zero, or running.
type Job struct {
	PID        int
	Session    string // the outermost agent process, which all its subagents share
	Submitted  time.Time
	Started    time.Time
	Estimate   Estimate
	High       Bytes     // Record.Highest of the command
	Footprint  Bytes     // memory its process tree holds now
	Highest    Bytes     // highest footprint so far
	Delegates  bool      // docker, gradle: a process that himem did not start does the work
	GrewAt     time.Time // when its peak last grew by 5 %
	Demand     float64   // cores its tree used or waited for, averaged over the last 15 s
	ProgressAt time.Time // when its tree last kept a tenth of a core busy or waiting, or moved 1 MB/s to or from the disk
}

func (j Job) Waiting() bool { return j.Started.IsZero() }

// Snapshot is the only input to Decide. Jobs are in order of Submitted, then PID.
type Snapshot struct {
	Now     time.Time
	Machine Machine
	Turns   Turns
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
	NeedsMac    Reason = "size"   // more memory than the Mac has after the floor, so it runs alone
	NeedsCores  Reason = "cores"
	TooHot      Reason = "hot"
	MemoryShort Reason = "short"
	Behind      Reason = "behind" // it fits, but another command is next
	NotItsTurn  Reason = "turn"   // it fits, but another session has had less of the Mac
)

var Reasons = []Reason{Fits, Alone, Settled, Small, Early,
	NeedsMemory, NeedsApps, NeedsMac, NeedsCores, TooHot, MemoryShort, Behind, NotItsTurn}

// Decision is the verdict on one waiting job. Position is zero when it starts, and can get
// worse while it waits, because sessions take turns. Wait is zero when the start cannot be
// predicted. Head and Delays are for Turns.Start.
type Decision struct {
	PID      int
	Start    bool
	Reason   Reason
	Position int
	Wait     time.Duration
	Head     bool // it starts as the head of the queue
	Delays   int  // PID of the head that it may delay, because it is short
}
