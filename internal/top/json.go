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

// The himem status --json schema allows new fields. Changing a field's
// meaning requires a new version. Times use RFC 3339 and durations use
// seconds. Unknown values are null. Lists are always arrays.
type document struct {
	Version   int        `json:"version"`
	Current   bool       `json:"current"`    // false after 90 seconds, when the lists may be stale
	UpdatedAt *time.Time `json:"updated_at"` // null before the first snapshot
	Machine   *machine   `json:"machine"`    // null for stale snapshots
	Waiting   []waiting  `json:"waiting"`    // current queue order
	Running   []running  `json:"running"`    // oldest queue position first, including retries
	Recent    []recent   `json:"recent"`     // newest first
}

type machine struct {
	CPUs        int         `json:"cpus"`
	Memory      sched.Bytes `json:"memory_bytes"`
	Free        sched.Bytes `json:"free_bytes"`     // free, speculative and purgeable pages, plus half the remaining file cache at normal pressure
	Expected    sched.Bytes `json:"expected_bytes"` // additional memory running commands may use
	Room        sched.Bytes `json:"room_bytes"`     // negative when overcommitted
	MemoryShort bool        `json:"memory_short"`   // critical pressure or a warning with heavy swap activity
	Hot         bool        `json:"hot"`            // trapping or sleeping
	Pressure    *string     `json:"pressure"`       // normal, warning, critical
	Thermal     *string     `json:"thermal"`        // nominal, moderate, heavy, trapping, sleeping
}

type command struct {
	PID     int    `json:"pid"`
	Command string `json:"command"` // leading words up to the first flag or URL
	Folder  string `json:"folder"`
	Agent   string `json:"agent"`
}

type waiting struct {
	command
	Session        string       `json:"session"` // shared by an agent and its subagents
	SubmittedAt    time.Time    `json:"submitted_at"`
	Starting       bool         `json:"starting"` // the daemon granted a start
	Reason         sched.Reason `json:"reason"`   // see sched.Reasons, which may grow
	ExpectedStart  *time.Time   `json:"expected_start_at"`
	ExpectedMemory sched.Bytes  `json:"expected_memory_bytes"`
}

type running struct {
	command
	Session        string      `json:"session"`
	Unscheduled    bool        `json:"unscheduled"` // ran without admission
	SubmittedAt    time.Time   `json:"submitted_at"`
	StartedAt      time.Time   `json:"started_at"`
	Progress       pace        `json:"progress"` // working, slow, idle or elsewhere (work outside the observed tree)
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
	Exit        *int        `json:"exit"` // exit code or 128 plus signal, null if unknown
	Peak        sched.Bytes `json:"peak_memory_bytes"`
	Unscheduled bool        `json:"unscheduled"`
}

func known[T comparable](v T) *T {
	if v == *new(T) {
		return nil
	}
	return &v
}

func writeJSON(out io.Writer, s state.State, now time.Time) error {
	d := document{Version: 1, UpdatedAt: known(s.Updated), Current: !s.Stale(now), Waiting: []waiting{}, Running: []running{}, Recent: []recent{}}
	if d.Current {
		m := s.Machine
		d.Machine = &machine{m.CPUs, m.RAM, m.Free, expected(s), s.ForAgents, m.MemoryShort, m.Hot, known(mac.PressureNames[s.Pressure]), known(mac.ThermalNames[s.Thermal])}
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
		d.Running = append(d.Running, running{command{j.PID, j.Command, j.Folder, j.Agent}, j.Session, j.Unscheduled(), j.Submitted, j.Started, p, last, j.Cores, j.Footprint, j.Expected(), known(j.Estimate.Duration.Seconds())})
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
	_, err = out.Write(append(terminalJSON(data), '\n'))
	return err
}

func terminalJSON(data []byte) []byte {
	escapeSecondByte := func(phrase []byte) []byte {
		return fmt.Appendf(nil, `%c\u%04x%s`, phrase[0], phrase[1], phrase[2:])
	}
	data = words.Denial.ReplaceAllFunc(data, escapeSecondByte)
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
