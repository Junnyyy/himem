// Package examples holds one state for each screen worth looking at.
package examples

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const gib = sched.GiB

var air = sched.Machine{CPUs: 10, RAM: 16 * gib, Free: 5*gib + 300*sched.MiB}

func gigabytes(n float64) sched.Bytes { return sched.Bytes(n * float64(gib)) }

// All returns the examples as they look at the moment now. The process start times match no
// process, so in a stale state every job counts as ended.
func All(now time.Time) map[string]state.State {
	all := fresh(now)
	all["asleep"] = fresh(now.Add(-2*time.Hour - 5*time.Minute))["quiet"]
	all["stopped"] = fresh(now.Add(-12 * time.Minute))["typical"]
	return all
}

func fresh(now time.Time) map[string]state.State {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	recent := []state.Past{
		{PID: 401, Command: "cargo test", Folder: "/Users/sam/code/himem", Agent: "Claude Code", Submitted: ago(3*time.Minute + 27*time.Second), Started: ago(2*time.Minute + 22*time.Second), Ended: ago(12 * time.Second), Peak: gigabytes(2.6)},
		{PID: 388, Command: "cargo clippy", Folder: "/Users/sam/code/himem", Agent: "Claude Code", Submitted: ago(4 * time.Minute), Started: ago(4 * time.Minute), Ended: ago(3*time.Minute + 48*time.Second), Peak: gigabytes(0.7), Exit: 101},
		{PID: 371, Command: "npm run build", Folder: "/Users/sam/.t3/worktrees/shop/t3-0a887f55-f66e50a8c48ba9bd/web", Agent: "Codex", Submitted: ago(8 * time.Minute), Ended: ago(6 * time.Minute), Exit: 143},
		{PID: 350, Command: "tsc", Folder: "/Users/sam/code/shop/web", Agent: "OpenCode", Submitted: ago(26 * time.Minute), Started: ago(26 * time.Minute), Ended: ago(25 * time.Minute), Peak: gigabytes(1.1), Unscheduled: true},
	}
	build := running(now, 410, "cargo build", "/Users/sam/code/himem", "Codex", ago(125*time.Second), 2.1, 3.0, 190*time.Second, 4.2)
	server := running(now, 377, "npm run dev", "/Users/sam/code/shop/web", "Claude Code", ago(14*time.Minute+2*time.Second), 0.3, 0.4, 0, 0)
	server.ProgressAt = ago(9*time.Minute + 12*time.Second)
	tests := running(now, 415, "pytest", "/Users/sam/code/api", "Claude Code", ago(48*time.Second), 0.6, 1.2, 80*time.Second, 0.4)
	tests.Slowed, tests.Demand = true, 4

	typical := state.State{Version: 1, Updated: now, Machine: air, Pressure: mac.PressureNormal, ForAgents: gigabytes(2.7),
		Jobs: []state.Job{server, build, tests,
			waiting(421, "xcodebuild test", "/Users/sam/code/walks/ios", "Claude Code", ago(72*time.Second), 3.4, 2, sched.NeedsMemory, 1, 98*time.Second),
			waiting(422, "cargo test", "/Users/sam/code/himem", "Codex", ago(20*time.Second), 3.0, 7.5, sched.Behind, 2, 0),
		},
		Recent: recent}

	first := typical // a first run has no history, so no start can be predicted
	unknown := running(now, 430, "docker build", "/Users/sam/code/api", "Codex", ago(5*time.Minute), 0.1, 3.0, 0, 0)
	unknown.Delegates = true
	first.Jobs = []state.Job{unknown, waiting(431, "cargo test", "/Users/sam/code/himem", "Claude Code", ago(95*time.Second), 3.0, 7.5, sched.MemoryShort, 1, 0),
		waiting(432, "tsc", "/Users/sam/code/shop/web", "Claude Code", ago(9*time.Second), 0.9, 1, sched.Behind, 2, 0)}
	first.Pressure, first.Thermal = mac.PressureCritical, mac.ThermalTrapping
	first.Machine.Free, first.Machine.MemoryShort, first.Machine.Hot, first.ForAgents = gigabytes(0.9), true, true, gigabytes(-0.1)

	crowded := state.State{Version: 1, Updated: now, Machine: air, Pressure: mac.PressureNormal, ForAgents: gigabytes(-0.8), Recent: recent}
	crowded.Machine.Free = gigabytes(2)
	for i := range 7 {
		j := running(now, 500+i, "swift test", fmt.Sprintf("/Users/sam/.t3/worktrees/walks/t3-%08x", 0x617a81c0+i), "Claude Code", ago(time.Duration(9-i)*47*time.Second), 0.4+0.2*float64(i), 1.5, 4*time.Minute, 1.3)
		j.Slowed, j.Demand = i%3 == 0, 3
		crowded.Jobs = append(crowded.Jobs, j)
	}
	for i := range 24 {
		reason := sched.Behind
		if i == 0 {
			reason = sched.NeedsApps
		}
		crowded.Jobs = append(crowded.Jobs, waiting(600+i, "go test", fmt.Sprintf("/Users/sam/code/service-%02d", i), "Codex", ago(time.Duration(200-i*7)*time.Second), 1.8, 7.5, reason, i+1, 0))
	}
	for i := range 16 {
		at := ago(time.Duration(i+1) * time.Hour)
		crowded.Recent = append(crowded.Recent, state.Past{PID: 300 - i, Command: "go vet", Folder: "/Users/sam/code/api", Agent: "Codex", Submitted: at, Started: at, Ended: at.Add(4 * time.Second), Peak: gigabytes(0.02)})
	}

	// Four commands of one session, and one that came last from a session that has had less.
	// The Mac is hot and tight on memory, and neither stops a start.
	turns := typical
	turns.Pressure, turns.Thermal = mac.PressureWarning, mac.ThermalHeavy
	turns.Jobs = []state.Job{build,
		waiting(441, "cargo clippy", "/Users/sam/code/himem", "Claude Code", ago(80*time.Second), 3.1, 2, sched.Behind, 2, 0),
		waiting(442, "cargo test", "/Users/sam/code/himem", "Claude Code", ago(79*time.Second), 3.2, 7.5, sched.NotItsTurn, 3, 0),
		waiting(443, "npm run build", "/Users/sam/code/shop/web", "Codex", ago(6*time.Second), 3.4, 4, sched.NeedsMemory, 1, 65*time.Second),
	}
	turns.Recent = slices.Insert(slices.Clone(recent), 1, state.Past{PID: 436, Command: "cargo build", Folder: "/Users/sam/code/himem", Agent: "Claude Code", Submitted: ago(5 * time.Minute), Started: ago(5 * time.Minute), Ended: ago(90 * time.Second), Peak: gigabytes(2.2), Exit: -1})

	names := typical // names that a terminal can get wrong
	names.Jobs = []state.Job{
		running(now, 701, "npm run 构建", "/Users/sam/代码/天気アプリ/フロントエンド", "Claude Code", ago(12*time.Second), 0.6, 1.2, 40*time.Second, 2.2),
		running(now, 702, "npm run build", "/Users/sam/code/👩‍💻 side ❤️ project", "Codex", ago(31*time.Second), 0.9, 1.2, 40*time.Second, 1.7),
		running(now, 703, "make", "/Users/sam/code/cafe\u0301", "", ago(33*time.Second), 0.1, 0.2, 40*time.Second, 1),
		waiting(704, "make", "/Users/sam/code/evil\x1b[2J\x1b[31m\nname", "Codex", ago(3*time.Second), 3, 7.5, sched.NeedsCores, 1, 20*time.Second),
	}

	quiet := state.State{Version: 1, Updated: now, Machine: air, Pressure: mac.PressureNormal, ForAgents: air.Free - gib, Recent: recent}
	return map[string]state.State{
		"typical": typical, "first-run": first, "crowded": crowded, "names": names,
		"quiet": quiet, "turns": turns,
		"empty": {Version: 1, Updated: now, Machine: air, Pressure: mac.PressureNormal, ForAgents: air.Free - gib},
	}
}

// Before returns made-up states of the minutes before s, oldest first. The memory of agents rises
// and falls as builds do. himem saw nothing for two of the minutes.
func Before(s state.State, minutes int) (past []state.State) {
	for ago := time.Duration(minutes) * time.Minute; ago > 0; ago -= 15 * time.Second {
		at := ago.Minutes()
		if at > 11 && at < 13 {
			continue
		}
		busy := math.Abs(math.Sin(at/2.6)) * (1 + 0.3*math.Sin(at*1.9))
		old := s
		old.Updated = s.Updated.Add(-ago)
		old.Machine.Free = min(max(s.Machine.Free+gigabytes(2.5-4.5*busy+0.6*math.Sin(at/7)), 0), s.Machine.RAM)
		old.Jobs = []state.Job{running(old.Updated, 1, "make", "/", "", old.Updated, 4.5*busy, 5, 0, 9*busy)}
		past = append(past, old)
	}
	return past
}

func running(now time.Time, pid int, command, folder, agent string, started time.Time, holds, needs float64, usual time.Duration, cores float64) state.Job {
	return state.Job{
		Job: sched.Job{PID: pid, Session: agent + folder, Submitted: started, Started: started, Footprint: gigabytes(holds), Highest: gigabytes(holds), Demand: cores, ProgressAt: now,
			Estimate: sched.Estimate{Memory: gigabytes(needs), Cores: cores, Duration: usual}},
		Command: command, Folder: folder, Agent: agent, Cores: cores,
	}
}

func waiting(pid int, command, folder, agent string, submitted time.Time, needs, cores float64, why sched.Reason, position int, wait time.Duration) state.Job {
	return state.Job{
		Job:     sched.Job{PID: pid, Session: agent + folder, Submitted: submitted, Estimate: sched.Estimate{Memory: gigabytes(needs), Cores: cores}},
		Command: command, Folder: folder, Agent: agent,
		Decision: sched.Decision{PID: pid, Reason: why, Position: position, Wait: wait},
	}
}
