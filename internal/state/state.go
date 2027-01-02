package state

import (
	"runtime/debug"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/caller"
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
	PID             int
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
	CompressorShare         int
	HighestCompressorShare  int
	Slowed                  bool
	Incomplete, Unscheduled bool
	Growth                  []Growth
	Lost                    *Lost `json:",omitempty"`
}

// Lost marks a run that himem didn't see end. Stopped then means that it was still waiting.
type Lost struct {
	Seen   time.Time
	Booted time.Time // when the Mac had last started as himem noticed the loss, zero if unknown
}

func (l Lost) Restarted() bool { return l.Booted.After(l.Seen) }

type RunID struct {
	PID       int
	Submitted int64
}

func (r Run) ID() RunID { return RunID{r.PID, r.Submitted.UnixNano()} }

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
	Keys         sched.Keys
}

func (j Job) Unscheduled() bool {
	return !j.Waiting() && j.Estimate.Memory == 0 && !j.Decision.Start
}

func (s State) SoFar(j Job) Run {
	r := Run{
		PID: j.PID, Submitted: j.Submitted, Agent: j.Agent, Session: j.Session, Command: j.Command, Family: caller.FamilyOf(j.Command),
		First: j.Keys.First(), Estimate: j.Estimate, Pressure: s.Pressure, Thermal: s.Thermal, Slowed: j.Slowed, Exit: -1,
	}
	if j.Waiting() {
		r.Stopped, r.Wait, r.Reason = true, s.Updated.Sub(j.Submitted), j.Decision.Reason
		return r
	}
	r.Wait, r.StartReason, r.StartRoom = j.Started.Sub(j.Submitted), j.Decision.Reason, j.Decision.Room
	r.Run = sched.Run{Peak: j.Highest, Duration: s.Updated.Sub(j.Started)}
	r.Incomplete, r.Unscheduled = true, j.Unscheduled()
	return r
}

func (s State) Lose(j Job, booted time.Time) Run {
	r := s.SoFar(j)
	r.Build, r.Lost = Build(), &Lost{Seen: s.Updated, Booted: booted}
	return r
}

const staleAfter = 90 * time.Second

func (s State) Stale(now time.Time) bool { return now.Sub(s.Updated) > staleAfter }
