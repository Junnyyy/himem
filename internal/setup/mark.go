package setup

import (
	"errors"
	"slices"
	"strings"
)

// leave is the reason himem will not touch a person's file. It is reported and is not a failure.
type leave string

func (l leave) Error() string { return string(l) }

const byHand leave = "someone edited the himem entry in it"

var errNotReversible = errors.New("himem could not work out how to undo its own edit, so it made none")

// mark knows how himem's text goes into one kind of file and how it comes out.
type mark interface {
	// add returns the edited text and the pieces it put in. Text that needs no edit comes back unchanged.
	add(text string, added []string) (string, []string, error)
	// cut removes every entry that is exactly himem's. Others are for the person to decide on.
	cut(text string, added []string) (string, error)
	// has reports whether any himem entry is left, edited or not.
	has(text string) bool
	blank() string // a file with nothing in it
	empty(text string) bool
}

// block is a run of whole lines at the end of a text file.
type block struct {
	text  string
	sign  string // in every version of the block, and in nothing else
	valid func(text string) error
}

func (b block) has(text string) bool   { return strings.Contains(text, b.sign) }
func (b block) blank() string          { return "" }
func (b block) empty(text string) bool { return strings.TrimSpace(text) == "" }

func (b block) add(text string, added []string) (string, []string, error) {
	nl := newline(text)
	ours := strings.ReplaceAll(b.text, "\n", nl)
	if at := findLines(text, ours); at >= 0 {
		return text, added, nil
	}
	if len(added) == 1 {
		old := strings.Trim(added[0], "\r\n")
		if at := findLines(text, old); at >= 0 {
			text = text[:at] + ours + text[at+len(old):]
			return text, []string{strings.Replace(added[0], old, ours, 1)}, nil
		}
	}
	if b.has(text) {
		return text, added, byHand
	}
	piece := ours + nl
	if text != "" && !strings.HasSuffix(text, "\n") {
		piece = nl + piece
	}
	after := text + piece
	if b.valid != nil {
		if err := b.valid(after); err != nil {
			return text, added, err
		}
	}
	if before, err := b.cut(after, []string{piece}); err != nil || before != text {
		return text, added, errNotReversible
	}
	return after, []string{piece}, nil
}

func (b block) cut(text string, added []string) (string, error) {
	for _, piece := range append(slices.Clone(added), strings.ReplaceAll(b.text, "\n", newline(text))) {
		ours := strings.Trim(piece, "\r\n")
		// himem's text begins with a newline when the file did not end with one.
		lead := piece[:strings.Index(piece, ours)]
		for at := findLines(text, ours); at >= 0; at = findLines(text, ours) {
			before := text[:at]
			_, rest, _ := strings.Cut(text[at+len(ours):], "\n")
			if rest == "" {
				before = strings.TrimSuffix(before, lead)
			}
			text = before + rest
		}
	}
	return text, nil
}

func newline(text string) string {
	if i := strings.IndexByte(text, '\n'); i > 0 && text[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// findLines returns where lines occurs as whole lines, or -1.
func findLines(text, lines string) int {
	if lines == "" {
		return -1
	}
	for from := 0; ; {
		at := strings.Index(text[from:], lines)
		if at < 0 {
			return -1
		}
		at += from
		rest := text[at+len(lines):]
		starts := at == 0 || text[at-1] == '\n'
		if starts && (rest == "" || strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\r\n")) {
			return at
		}
		from = at + 1
	}
}
