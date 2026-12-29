package setup

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
)

// Edits are made in the text of a settings file, at the positions that the decoder reports.
// Writing the decoded values again would lose the order of the keys, the spacing and long numbers.

// part is one member of an object or a list. Its value is text[at:end].
type part struct {
	name           string
	start, at, end int // it starts with its name
}

// inside returns the members of the object or list that starts at text[open]. The text is valid.
func inside(text string, open int) (parts []part) {
	dec := jsontext.NewDecoder(strings.NewReader(text[open:]))
	_, _ = dec.ReadToken()
	next := func() (value jsontext.Value, start, end int) {
		value, _ = dec.ReadValue()
		end = open + int(dec.InputOffset())
		return value, end - len(value), end
	}
	for kind := dec.PeekKind(); kind != '}' && kind != ']'; kind = dec.PeekKind() {
		var p part
		value, start, end := next()
		p.start, p.at, p.end = start, start, end
		if text[open] == '{' {
			_ = json.Unmarshal(value, &p.name)
			_, p.at, p.end = next()
		}
		parts = append(parts, p)
	}
	return parts
}

// member returns the index of a name in an object, or -1.
func member(parts []part, name string) int {
	return slices.IndexFunc(parts, func(p part) bool { return p.name == name })
}

// object returns where the object of a settings file starts.
func object(text string) (open int, err error) {
	if strings.TrimSpace(text) == "" {
		return 0, leave{"it is empty, which is not valid JSON", "Put {} in it"}
	}
	if _, err := jsontext.AppendFormat(nil, []byte(text)); err != nil {
		return 0, leave{"it is not valid JSON (" + strings.TrimPrefix(err.Error(), "jsontext: ") + ")", "Correct it"}
	}
	if open = strings.IndexAny(text, "{["); strings.TrimSpace(text)[0] != '{' {
		return 0, leave{"it is not a JSON object", "Correct it"}
	}
	return open, nil
}

// insert puts a value last into the object or list that starts at text[open], in the style of
// the text around it.
func insert(text string, open int, name string, value any) string {
	parts := inside(text, open)
	line := text[strings.LastIndexByte(text[:open], '\n')+1:]
	outer := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	unit, spread := style(text)
	at, before, after := open+1, "\n"+outer+unit, "\n"+outer
	if len(parts) > 0 {
		at, after = parts[len(parts)-1].end, ""
		gap := strings.ReplaceAll(text[open+1:parts[0].start], "\r", "")
		before = gap[max(0, strings.LastIndexByte(gap, '\n')):]
		spread = strings.HasPrefix(before, "\n")
	} else if strings.Contains(text[at:at+strings.IndexAny(text[at:], "]}")], "\n") {
		after = ""
	}
	options, space := []json.Options{}, ""
	if spread {
		options, space = append(options, jsontext.WithIndent(unit), jsontext.WithIndentPrefix(before[1:])), " "
	} else {
		before, after = "", ""
	}
	if len(parts) > 0 {
		before = "," + before
	}
	if name != "" {
		before += `"` + name + `":` + space
	}
	data, _ := json.Marshal(value, options...)
	return text[:at] + strings.ReplaceAll(before+string(data)+after, "\n", newline(text)) + text[at:]
}

// style returns one step of indentation, and whether the object in text is spread over lines.
func style(text string) (unit string, spread bool) {
	_, inside, _ := strings.Cut(text, "{")
	rest := strings.TrimLeft(inside, " \t\r\n")
	gap := strings.ReplaceAll(inside[:len(inside)-len(rest)], "\r", "")
	i := strings.LastIndexByte(gap, '\n')
	if strings.HasPrefix(rest, "}") || i < 0 {
		return "  ", strings.HasPrefix(rest, "}")
	}
	return gap[i+1:], true
}

// remove cuts member i of the object or list that starts at text[open], and one comma.
func remove(text string, open, i int) string {
	parts := inside(text, open)
	switch {
	case i > 0:
		return text[:parts[i-1].end] + text[parts[i].end:]
	case len(parts) > 1:
		return text[:parts[0].start] + text[parts[1].start:]
	}
	end := parts[0].end
	return text[:open+1] + text[end+strings.IndexAny(text[end:], "]}"):]
}
