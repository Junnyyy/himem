package words

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/Junnyyy/himem/internal/sched"
)

var why = map[sched.Reason]string{
	sched.NeedsMemory: "Other agent commands hold the memory it needs, or will need it.",
	sched.NeedsApps:   "Other apps on this Mac are using the memory it needs.",
	sched.NeedsMac:    "It is expected to need more memory than this Mac can give, so it waits to run alone.",
	sched.NeedsCores:  "The running commands are expected to need the processor cores.",
	sched.TooHot:      "The Mac is too hot to start another command beside the running ones.",
	sched.MemoryShort: "macOS reports that memory is short.",
	sched.Behind:      "Another command is ahead of it in the queue.",
	sched.NotItsTurn:  "Another agent has had less of this Mac, so its command goes first.",
}

func Why(r sched.Reason) string { return why[r] }

var started = map[sched.Reason]string{
	sched.Fits:    "There was room for it.",
	sched.Alone:   "No other agent command was running, so waiting would not have helped.",
	sched.Settled: "Waiting for the running commands would not have helped.",
	sched.Small:   "It was known to be small.",
	sched.Early:   "It was short enough to pass the command ahead of it.",
}

func Started(r sched.Reason) string { return started[r] }

// Denial matches what makes Codex take a failed command for one that was blocked.
var Denial = regexp.MustCompile(`(?i)sandbox|permission denied|operation not permitted|read-only file system|failed to write file|seccomp|landlock`)

// An escape sequence in a folder name can clear the screen. Joiners and
// variation selectors can make the same emoji occupy different widths.
func Name(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == ' ' || unicode.IsGraphic(r) && !unicode.Is(unicode.Variation_Selector, r) && !unicode.IsSpace(r):
			return r
		case unicode.In(r, unicode.Cf, unicode.Variation_Selector):
			return -1
		}
		return '?'
	}, name)
	return Denial.ReplaceAllStringFunc(name, func(phrase string) string { return phrase[:1] + "…" })
}
