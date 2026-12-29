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
	// add returns the text with today's version in it, and the pieces of that version. It replaces
	// a known version. Text that needs no edit comes back as it is.
	add(text string, known []version) (string, version, error)
	// cut removes every entry that is exactly today's or a known version. Others are for the
	// person to decide on.
	cut(text string, known []version) (string, error)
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

func (b block) add(text string, known []version) (string, version, error) {
	nl := newline(text)
	ours := strings.ReplaceAll(b.text, "\n", nl)
	if findLines(text, ours) >= 0 {
		return text, nil, nil
	}
	for _, piece := range slices.Concat(known...) {
		old := strings.Trim(piece, "\r\n")
		if at := findLines(text, old); at >= 0 {
			return text[:at] + ours + text[at+len(old):], version{strings.Replace(piece, old, ours, 1)}, nil
		}
	}
	if b.has(text) {
		return text, nil, byHand
	}
	piece := ours + nl
	if text != "" && !strings.HasSuffix(text, "\n") {
		piece = nl + piece
	}
	after := text + piece
	if b.valid != nil {
		if err := b.valid(after); err != nil {
			return text, nil, err
		}
	}
	if before, err := b.cut(after, []version{{piece}}); err != nil || before != text {
		return text, nil, errNotReversible
	}
	return after, version{piece}, nil
}

func (b block) cut(text string, known []version) (string, error) {
	today := strings.ReplaceAll(b.text, "\n", newline(text))
	for _, piece := range append(slices.Concat(known...), today) {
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

// whole is a file that is himem's from the first byte to the last. Only the record can tell it
// from a copy that a person put there.
type whole struct{ text string }

const notWritten leave = "someone changed it, or himem did not write it"

func (w whole) has(text string) bool   { return text != "" }
func (w whole) blank() string          { return "" }
func (w whole) empty(text string) bool { return text == "" }

func (w whole) add(text string, known []version) (string, version, error) {
	if text == w.text {
		return text, nil, nil
	}
	if _, err := w.cut(text, known); err != nil && text != "" {
		return text, nil, err
	}
	return w.text, version{w.text}, nil
}

func (w whole) cut(text string, known []version) (string, error) {
	if slices.ContainsFunc(known, func(v version) bool { return slices.Equal(v, version{text}) }) {
		return "", nil
	}
	return text, notWritten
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
