// Package state is the file the daemon publishes and every reader shares.
package state

import (
	"time"

	"github.com/Junnyyy/himem/internal/sched"
)

const Version = 1

type State struct {
	Version   int
	Updated   time.Time
	Machine   sched.Machine
	ForAgents sched.Bytes // room left after the floor and what running jobs have yet to use
	Jobs      []Job
}

// Job is a sched.Job with what a person or an agent needs to recognise it.
type Job struct {
	sched.Job
	ProcessStart uint64 // with PID, identifies the process
	Command      string // already safe to print
	Folder       string
	Agent        string
	Peak         sched.Bytes
	Cores        float64 // used recently
	Slowed       bool    // ready to run, but other work holds the processor
	Decision     sched.Decision
}
