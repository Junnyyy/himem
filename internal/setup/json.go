package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// node is a JSON value and its place in the text. encoding/json loses key order, spacing and
// long numbers on the way through a map, so edits are made in the text at these positions.
type node struct {
	start, end int
	kind       json.Delim // '{', '[', or 0
	keys       []string   // of an object
	at         []int      // where each child starts, key included
	items      []node
}

func parse(text string) (node, error) {
	if strings.TrimSpace(text) == "" {
		return node{}, leave("it is empty, and the least that JSON allows is {}")
	}
	if !json.Valid([]byte(text)) {
		return node{}, leave("it is not valid JSON")
	}
	p := &parser{text: text, dec: json.NewDecoder(strings.NewReader(text))}
	p.dec.UseNumber()
	return p.value(p.next())
}

type parser struct {
	text string
	dec  *json.Decoder
}

// next returns the start of the next token. Only spacing, commas and colons lie between tokens.
func (p *parser) next() int {
	at := int(p.dec.InputOffset())
	return at + len(p.text[at:]) - len(strings.TrimLeft(p.text[at:], " \t\r\n,:"))
}

func (p *parser) value(start int) (node, error) {
	token, err := p.dec.Token()
	if err != nil {
		return node{}, err
	}
	n := node{start: start}
	if kind, ok := token.(json.Delim); ok {
		n.kind = kind
		for p.dec.More() {
			at := p.next()
			n.at = append(n.at, at)
			if kind == '{' {
				key, err := p.dec.Token()
				if err != nil {
					return node{}, err
				}
				n.keys = append(n.keys, key.(string))
				at = p.next()
			}
			item, err := p.value(at)
			if err != nil {
				return node{}, err
			}
			n.items = append(n.items, item)
		}
		if _, err := p.dec.Token(); err != nil {
			return node{}, err
		}
	}
	n.end = int(p.dec.InputOffset())
	return n, nil
}

// child returns the index of key, or -1. JSON readers disagree about a repeated key.
func (n node) child(key string) (int, error) {
	found := -1
	for i, k := range n.keys {
		if k != key {
			continue
		}
		if found >= 0 {
			return -1, leave(fmt.Sprintf("it has the key %q twice", key))
		}
		found = i
	}
	return found, nil
}

// path follows keys that occur once, down to a list.
func (n node) path(keys ...string) (node, bool) {
	for _, key := range keys {
		i, err := n.child(key)
		if err != nil || i < 0 {
			return node{}, false
		}
		n = n.items[i]
	}
	return n, n.kind == '['
}

// repeats reports whether an object in n has a key twice, which decode would hide.
func (n node) repeats() bool {
	return len(slices.Compact(slices.Sorted(slices.Values(n.keys)))) < len(n.keys) || slices.ContainsFunc(n.items, node.repeats)
}

// insert adds value as the last child of n in the style of the text around it.
// It returns the new text and the piece it put in.
func (n node) insert(text, key string, value any) (string, string) {
	unit, spread := style(text)
	inside := text[n.start+1 : n.end-1]
	line := text[strings.LastIndexByte(text[:n.start], '\n')+1:]
	outer := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	indent, at := outer+unit, n.start+1
	before, after := "", ""
	if len(n.items) > 0 {
		at, before = n.items[len(n.items)-1].end, ","
		gap := text[n.start+1 : n.at[0]]
		i := strings.LastIndexByte(gap, '\n')
		spread, indent = i >= 0, gap[i+1:]
	} else if spread && !strings.Contains(inside, "\n") {
		after = "\n" + outer
	}

	name, encoded := "", []byte(nil)
	if key != "" {
		name = fmt.Sprintf("%q:", key)
	}
	if spread {
		before += "\n" + indent
		if key != "" {
			name += " "
		}
		encoded, _ = json.MarshalIndent(value, indent, unit)
	} else {
		encoded, _ = json.Marshal(value)
	}
	piece := strings.ReplaceAll(before+name+string(encoded)+after, "\n", newline(text))
	return text[:at] + piece + text[at:], piece
}

// style returns one step of indentation, and whether the object in text is spread over lines.
func style(text string) (unit string, spread bool) {
	_, inside, _ := strings.Cut(text, "{")
	rest := strings.TrimLeft(inside, " \t\r\n")
	if strings.HasPrefix(rest, "}") {
		return "  ", true
	}
	gap := inside[:len(inside)-len(rest)]
	i := strings.LastIndexByte(gap, '\n')
	if i < 0 {
		return "  ", false
	}
	return gap[i+1:], true
}

// remove cuts child i and the comma that belonged to it.
func (n node) remove(text string, i int) string {
	last := len(n.items) - 1
	switch {
	case last == 0:
		return text[:n.start+1] + text[n.end-1:]
	case i == last:
		return text[:n.items[i-1].end] + text[n.items[i].end:]
	default:
		return text[:n.at[i]] + text[n.at[i+1]:]
	}
}

// decode reads a value for comparison. The text is known to be valid.
func decode(text string) any {
	var v any
	dec := json.NewDecoder(bytes.NewReader([]byte(text)))
	dec.UseNumber()
	_ = dec.Decode(&v)
	return v
}
