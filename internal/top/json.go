package top

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/words"
)

// document is the answer to `himem status --json`. It is a promise to other programs, so it is
// apart from state.State, which the daemon may change. Fields may be added. A change to what a
// field means raises Version.
//
// Times are RFC 3339 and durations are seconds. A null means that himem does not know.
// The lists are never null.
type document struct {
	Version   int        `json:"version"`
	Current   bool       `json:"current"`    // false when the state is over 90 s old; the lists then hold what himem last saw, ended or not
	UpdatedAt *time.Time `json:"updated_at"` // null when himem has never scheduled a command
	Machine   *machine   `json:"machine"`    // null unless current
	Waiting   []waiting  `json:"waiting"`    // in queue order, which can change
	Running   []running  `json:"running"`    // asked for first, first
	Recent    []recent   `json:"recent"`     // newest first
}

type machine struct {
	CPUs        int         `json:"cpus"`
	Memory      sched.Bytes `json:"memory_bytes"`
	Free        sched.Bytes `json:"free_bytes"`     // without compressing: free and purgeable pages, and half of the file cache while pressure is normal
	Expected    sched.Bytes `json:"expected_bytes"` // what running commands have yet to take
	Room        sched.Bytes `json:"room_bytes"`     // what a new command may take; negative when overcommitted
	MemoryShort bool        `json:"memory_short"`   // stops new starts, unlike a pressure warning alone
	Hot         bool        `json:"hot"`            // stops new starts, unlike the thermal level heavy
	Pressure    *string     `json:"pressure"`       // normal, warning, critical
	Thermal     *string     `json:"thermal"`        // nominal, moderate, heavy, trapping, sleeping
}

type command struct {
	PID     int    `json:"pid"`
	Command string `json:"command"` // the tool and its plain words before the first flag or URL
	Folder  string `json:"folder"`
	Agent   string `json:"agent"`
}

type waiting struct {
	command
	Session        string       `json:"session"` // equal for commands of one agent and its subagents
	SubmittedAt    time.Time    `json:"submitted_at"`
	Starting       bool         `json:"starting"` // told to start, and about to
	Reason         sched.Reason `json:"reason"`   // memory, apps, size, cores, hot, short, behind, turn; others when starting; expect new ones
	ExpectedStart  *time.Time   `json:"expected_start_at"`
	ExpectedMemory sched.Bytes  `json:"expected_memory_bytes"`
}

type running struct {
	command
	Session        string      `json:"session"`
	Unscheduled    bool        `json:"unscheduled"` // himem did not admit it, and expects nothing of it
	SubmittedAt    time.Time   `json:"submitted_at"`
	StartedAt      time.Time   `json:"started_at"`
	Progress       pace        `json:"progress"` // working, slow (other work holds the processor), idle, elsewhere (in a process that himem does not see)
	ProgressAt     time.Time   `json:"progress_at"`
	Cores          float64     `json:"cores"`
	Memory         sched.Bytes `json:"memory_bytes"`
	ExpectedMemory sched.Bytes `json:"expected_memory_bytes"`
	Usual          *float64    `json:"usual_seconds"`
}

type recent struct {
	command
	SubmittedAt time.Time   `json:"submitted_at"`
	StartedAt   *time.Time  `json:"started_at"` // null when it never ran
	EndedAt     time.Time   `json:"ended_at"`
	Exit        *int        `json:"exit"` // exit code, or 128 plus the signal; null when it never ran or himem missed it
	Peak        sched.Bytes `json:"peak_memory_bytes"`
	Unscheduled bool        `json:"unscheduled"`
}

// known turns the state's zero values for "unknown" into null.
func known[T comparable](v T) *T {
	if v == *new(T) {
		return nil
	}
	return &v
}

var (
	pressures = map[uint32]string{mac.PressureNormal: "normal", mac.PressureWarning: "warning", mac.PressureCritical: "critical"}
	thermals  = map[uint64]string{mac.ThermalNominal: "nominal", mac.ThermalModerate: "moderate", mac.ThermalHeavy: "heavy", mac.ThermalTrapping: "trapping", mac.ThermalSleeping: "sleeping"}
)

func writeJSON(out io.Writer, s state.State, now time.Time) error {
	d := document{Version: 1, UpdatedAt: known(s.Updated), Current: !stale(s, now), Waiting: []waiting{}, Running: []running{}, Recent: []recent{}}
	if d.Current {
		m := s.Machine
		d.Machine = &machine{m.CPUs, m.RAM, m.Free, expected(s), s.ForAgents, m.MemoryShort, m.Hot, known(pressures[s.Pressure]), known(thermals[s.Thermal])}
	}
	queue, started := split(s.Jobs)
	for _, j := range queue {
		w := waiting{command: command{j.PID, j.Command, j.Folder, j.Agent}, Session: j.Session, SubmittedAt: j.Submitted, Starting: j.Decision.Start, Reason: j.Decision.Reason, ExpectedMemory: j.Estimate.Memory}
		if j.Decision.Wait > 0 {
			w.ExpectedStart = known(s.Updated.Add(j.Decision.Wait))
		}
		d.Waiting = append(d.Waiting, w)
	}
	for _, j := range started {
		p, last := paceOf(j, s.Updated)
		d.Running = append(d.Running, running{command{j.PID, j.Command, j.Folder, j.Agent}, j.Session, unscheduled(j), j.Submitted, j.Started, p, last, j.Cores, j.Footprint, j.Expected(), known(j.Estimate.Duration.Seconds())})
	}
	for _, p := range s.Recent {
		r := recent{command{p.PID, p.Command, p.Folder, p.Agent}, p.Submitted, known(p.Started), p.Ended, &p.Exit, p.Peak, p.Unscheduled}
		if p.Exit < 0 || p.Started.IsZero() && !p.Unscheduled {
			r.Exit = nil
		}
		d.Recent = append(d.Recent, r)
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	_, err = out.Write(append(harmless(data), '\n'))
	return err
}

// harmless escapes what a terminal or Codex could misread. The values stay the same. It is the
// second letter of a phrase that is escaped, since the first can belong to an escape already.
func harmless(data []byte) []byte {
	data = words.Denial.ReplaceAllFunc(data, func(phrase []byte) []byte {
		return fmt.Appendf(nil, `%c\u%04x%s`, phrase[0], phrase[1], phrase[2:])
	})
	var out []byte
	for _, r := range string(data) {
		if r < 0x80 || unicode.IsGraphic(r) {
			out = utf8.AppendRune(out, r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			out = fmt.Appendf(out, `\u%04x`, unit)
		}
	}
	return out
}
