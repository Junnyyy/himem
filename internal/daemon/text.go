// Package daemon owns the queue, process observations and scheduling decisions.
package daemon

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/sched"
)

var messages = struct {
	reason                                                map[sched.Reason]string
	queued, still, expected, unknown, instructions, retry string
	start, waited, alone, settled, short, busy            string
	stopped, unscheduled, missing, failed                 string
}{
	reason: map[sched.Reason]string{
		sched.NeedsMemory: "Other agents' commands are using the memory it needs.",
		sched.NeedsApps:   "Other apps on this Mac are using the memory it needs.",
		sched.NeedsCores:  "Other agents' commands are using all processor cores.",
		sched.TooHot:      "The Mac is too hot to run more than one command.",
		sched.MemoryShort: "macOS reports that memory is short.",
		sched.NotItsTurn:  "Another agent has had less of this Mac, so its command goes first.",
		sched.Behind:      "Another command is next in line for the free memory.",
	},
	queued:       "himem: NOT STARTED YET: %s is queued, position %d of %d for now. %s",
	still:        "himem: still queued after %s: %s, position %d of %d for now. %s",
	expected:     "Expected start: in about %s.",
	unknown:      "Expected start: unknown because himem cannot tell when the commands ahead will finish.",
	instructions: "himem: %s It starts by itself, so keep it running and do not start a second copy. Details: himem status",
	retry:        "himem: If it is stopped before a line that says \"starting\", it did nothing and is safe to run again.",
	start:        "himem: starting %s now.",
	waited:       "himem: starting %s now, after %s in the queue. The output below is its own.",
	alone:        " Memory is short, but no other agent command is running, so waiting would not help. It may be slow.",
	settled:      " Memory is short, and the commands ahead show no sign of ending. It may be slow.",
	short:        " Memory is short. It may be slow.",
	busy:         " Other work is using most of the processor, so it may be slow. `himem status` shows whether it is making progress.",
	stopped:      "himem: stopped while still queued. %s never started, so this is not a failure of the command.",
	unscheduled:  "himem: starting %s now without scheduling, because himem is not answering. The command itself is not affected.",
	missing:      "himem: could not find the real %s on PATH.",
	failed:       "himem: could not execute %s.",
}

var denials = []string{"sandbox", "permission denied", "operation not permitted", "read-only file system", "failed to write file", "seccomp", "landlock"}

// Only a plain prefix is public. The full argv is used solely for hashing.
func display(argv []string) string {
	name := filepath.Base(argv[0])
	out := name
	for _, a := range argv[1:] {
		if a == "" || strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+") || len(out)+1+len(a) > 80 ||
			strings.IndexFunc(a, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._/-:@", r)
			}) >= 0 {
			break
		}
		out += " " + a
	}
	for _, s := range denials {
		if strings.Contains(strings.ToLower(out), s) {
			return name
		}
	}
	return out
}

func Notices(argv []string) caller.Notices {
	name := filepath.Base(argv[0])
	cmd := "`" + display(argv) + "`"
	return caller.Notices{
		Stopped:     fmt.Sprintf(messages.stopped, cmd),
		Unscheduled: fmt.Sprintf(messages.unscheduled, cmd),
		Starting:    fmt.Sprintf(messages.start, cmd),
		Missing:     fmt.Sprintf(messages.missing, name),
		Failed:      fmt.Sprintf(messages.failed, name),
	}
}

func duration(d time.Duration) string { return max(time.Second, d.Round(time.Second)).String() }

func queueText(command string, d sched.Decision, total int, waited time.Duration, first bool) []string {
	cmd := "`" + command + "`"
	when := messages.unknown
	if d.Wait > 0 {
		when = fmt.Sprintf(messages.expected, duration(d.Wait))
	}
	if !first {
		return []string{fmt.Sprintf(messages.still, duration(waited), cmd, d.Position, total, when)}
	}
	return []string{fmt.Sprintf(messages.queued, cmd, d.Position, total, messages.reason[d.Reason]), fmt.Sprintf(messages.instructions, when), messages.retry}
}

func startText(command string, reason sched.Reason, waited time.Duration, queued, short, busy, alone bool) string {
	cmd := "`" + command + "`"
	line := fmt.Sprintf(messages.start, cmd)
	if short {
		switch {
		case reason == sched.Settled:
			return line + messages.settled
		case reason == sched.Alone && alone:
			return line + messages.alone
		default:
			return line + messages.short
		}
	}
	if !queued && waited < time.Second {
		return ""
	}
	if busy {
		return line + messages.busy
	}
	return fmt.Sprintf(messages.waited, cmd, duration(waited))
}

func nextNotice(waited time.Duration) time.Duration {
	switch {
	case waited < time.Second:
		return time.Second
	case waited < 30*time.Second:
		return 30 * time.Second
	case waited < time.Minute:
		return time.Minute
	default:
		return waited.Truncate(2*time.Minute) + 2*time.Minute
	}
}
