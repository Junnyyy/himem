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
	Pressure  uint32
	Thermal   uint64
	ForAgents sched.Bytes
	Jobs      []Job
	Recent    []Past
}

type Past struct {
	PID         int
	Command     string
	Folder      string
	Agent       string
	Submitted   time.Time
	Started     time.Time
	Ended       time.Time
	Peak        sched.Bytes
	Exit        int
	Unscheduled bool
}

var Build = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
})

func ToldToEnd(exit int) bool {
	const bySignal = 128
	return exit == bySignal+int(unix.SIGHUP) || exit == bySignal+int(unix.SIGINT) || exit == bySignal+int(unix.SIGTERM)
}

type Run struct {
	Build           string
	Submitted       time.Time
	Agent, Session  string
	Command, Family string
	First           bool
	Estimate        sched.Estimate
	sched.Run
	Wait                    time.Duration
	Reason                  sched.Reason
	StartReason             sched.Reason
	StartRoom               sched.Bytes
	Stopped                 bool
	Copy                    bool
	Exit                    int
	Concurrent              bool
	Pressure                uint32
	Thermal                 uint64
	Free, LowestFree        sched.Bytes
	SwapOut                 sched.Bytes
	CompressorShare         int // percent of the memory that isn't wired, 0 if unknown
	HighestCompressorShare  int
	Slowed                  bool
	Incomplete, Unscheduled bool
	Growth                  []Growth
}

type Growth struct {
	After, CPU time.Duration
	Highest    sched.Bytes
}

type Job struct {
	sched.Job
	ProcessStart uint64
	Place        time.Time
	Command      string
	Folder       string
	Agent        string
	Cores        float64
	Slowed       bool
	Decision     sched.Decision
}

func (j Job) Unscheduled() bool {
	return !j.Waiting() && j.Estimate.Memory == 0 && !j.Decision.Start
}

const staleAfter = 90 * time.Second

func (s State) Stale(now time.Time) bool { return now.Sub(s.Updated) > staleAfter }
