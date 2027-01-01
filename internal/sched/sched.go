package sched

import "time"

type Bytes int64

const (
	MiB Bytes = 1 << 20
	GiB Bytes = 1 << 30
)

type Machine struct {
	CPUs        int
	RAM         Bytes
	Free        Bytes
	MemoryShort bool
	Hot         bool // so hot that macOS stops work by itself
}

func (m Machine) floor() Bytes { return max(GiB, m.RAM/16) }

func (m Machine) tight() bool { return m.MemoryShort || m.Free < m.floor() }

func (m Machine) coreLimit() float64 { return 1.5 * float64(m.CPUs) }

type Estimate struct {
	Memory   Bytes
	Most     Bytes
	Cores    float64
	Duration time.Duration
	Times    [keptRuns]time.Duration
}

type Run struct {
	Peak      Bytes
	Elsewhere Bytes
	Cores     float64
	Duration  time.Duration
	Clean     bool
	Served    bool
}

type Record struct {
	Runs  []Run
	Peaks []Peak
}

type Peak struct {
	Bytes
	At time.Time
}

type Job struct {
	PID        int
	Session    string
	Submitted  time.Time
	Started    time.Time
	Estimate   Estimate
	High       Bytes
	Footprint  Bytes
	Highest    Bytes
	Delegates  bool
	GrewAt     time.Time
	Demand     float64
	ProgressAt time.Time
}

func (j Job) Waiting() bool { return j.Started.IsZero() }

type Snapshot struct {
	Now     time.Time
	Machine Machine
	Turns   Turns
	Jobs    []Job
}

type Reason string

const (
	Fits    Reason = "fits"
	Alone   Reason = "alone"
	Settled Reason = "settled"
	Small   Reason = "small"
	Early   Reason = "early"

	NeedsMemory Reason = "memory"
	NeedsApps   Reason = "apps"
	NeedsMac    Reason = "size"
	NeedsCores  Reason = "cores"
	TooHot      Reason = "hot"
	MemoryShort Reason = "short"
	Behind      Reason = "behind"
	NotItsTurn  Reason = "turn"
)

var Reasons = []Reason{Fits, Alone, Settled, Small, Early,
	NeedsMemory, NeedsApps, NeedsMac, NeedsCores, TooHot, MemoryShort, Behind, NotItsTurn}

type Decision struct {
	PID      int
	Start    bool
	Reason   Reason
	Room     Bytes
	Position int
	Wait     time.Duration
	Head     bool
	Delays   int
}
