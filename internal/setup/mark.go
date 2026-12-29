package setup

import (
	"slices"
	"strings"
)

// leave is why himem will not change a person's file, and what the person can do about it. It is
// said, and is not a failure.
type leave struct{ why, cure string }

func (l leave) Error() string { return l.why }

// mark knows himem's entry in one kind of file.
type mark struct {
	what    string                                     // the entry, for a person who has to delete it
	blank   string                                     // the file with nothing in it
	current func(text string) bool                     // the text holds today's entry
	has     func(text string) bool                     // it holds any entry. By sight, so no reason to delete.
	add     func(text string) (string, error)          // puts today's entry into a text without one
	cut     func(text string, e entry) (string, error) // takes out what e put in, and nothing that only looks like it
}

func (c Config) mark(kind string) mark {
	switch kind {
	case "claude":
		return mark{"the hooks in it that run ~/.himem/bin/himem", "{}\n", currentHooks, hasHooks, addHooks, cutHooks}
	case "codex":
		return codexMark
	case "zsh":
		return zshMark
	}
	return c.plistMark()
}

// sessionText is written for an agent that has never heard of himem. It states facts, because
// Claude Code may treat orders in a hook as an attack. It must not hold a phrase that Codex
// reads as a denial. See TestTextNeverLooksLikeADenial.
const sessionText = `Several coding agents share this Mac. A tool called himem starts their heavy commands, such as builds, tests and installs, when there is room for them. Type commands as usual; himem is already in the path.
- A command may wait before it starts. Lines beginning "himem:" on stderr say why. A pipe or redirect hides them.
- If a command is silent or slow, run ` + "`himem status`" + `. It lists what is running, what is waiting, and how long finished commands waited.
- Waiting counts toward your tool's timeout, so a long timeout or a background run suits builds and tests.
- A command stopped while it was queued did nothing, and can be run again.`

const (
	codexBegin = "<!-- himem:begin -->"
	codexEnd   = "<!-- himem:end -->"
	codexText  = codexBegin + "\n" + sessionText + "\n" + codexEnd
)

var (
	codexMark = block(codexText, codexBegin, "the block in it from "+codexBegin+" to "+codexEnd, func(string) error { return nil })
	zshMark   = block(zshLine, ".himem/path.zsh", "the line in it that sources ~/.himem/path.zsh", standsAlone)
)

// block is the mark for whole lines at the end of a text. The sign is in every version of them.
// fits refuses a place where the lines would be read as part of what is above them.
func block(lines, sign, what string, fits func(above string) error) mark {
	return mark{
		what:    what,
		current: func(text string) bool { return holdsLines(text, lines) },
		has:     func(text string) bool { return strings.Contains(text, sign) },
		add: func(text string) (string, error) {
			nl := newline(text)
			if text != "" && !strings.HasSuffix(text, "\n") {
				text += nl
			}
			return text + strings.ReplaceAll(lines+"\n", "\n", nl), fits(text)
		},
		cut: func(text string, e entry) (string, error) {
			ours := strings.TrimLeft(string(e.After[len(e.Before):]), "\r\n")
			start, end := findLines(text, ours)
			if start < 0 {
				return text, nil
			}
			if holdsLines(text[end:], ours) {
				return text, twice
			}
			return text[:start] + text[end:], fits(text[:start])
		},
	}
}

var twice = leave{"it holds the himem entry twice", "Delete one of the two"}

func newline(text string) string {
	if i := strings.IndexByte(text, '\n'); i > 0 && text[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

func holdsLines(text, lines string) bool {
	start, _ := findLines(text, lines)
	return start >= 0
}

// findLines returns the first place where text has these whole lines, or -1. Line ends may
// differ, because an editor can convert them all.
func findLines(text, lines string) (start, end int) {
	have, want := slices.Collect(strings.Lines(text)), slices.Collect(strings.Lines(lines))
	same := func(a, b string) bool { return strings.TrimRight(a, "\r\n") == strings.TrimRight(b, "\r\n") }
	for i := 0; i+len(want) <= len(have); i++ {
		if here := have[i : i+len(want)]; slices.EqualFunc(here, want, same) {
			return start, start + len(strings.Join(here, ""))
		}
		start += len(have[i])
	}
	return -1, -1
}
