package setup

import (
	"encoding/json"
	"reflect"
	"strings"
)

// The command is the same on every Mac, so settings.json can be shared between them.
// A Go panic exits with 2, which Claude Code reads as "block this", hence the last part.
const (
	hookSign    = ` hook claude s` // session-start or subagent-start
	hookCommand = `"$HOME/.himem/bin/himem" hook claude `
	hookGuard   = ` || exit 0`
)

type hookEvent struct{ name, arg string }

var hookEvents = []hookEvent{{"SessionStart", "session-start"}, {"SubagentStart", "subagent-start"}}

type hookGroup struct {
	Hooks []hookEntry `json:"hooks"`
}

type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

func (e hookEvent) group() hookGroup {
	return hookGroup{Hooks: []hookEntry{{Type: "command", Command: hookCommand + e.arg + hookGuard, Timeout: 5}}}
}

// hooks is the mark in Claude Code's settings.json.
type hooks struct{}

func (hooks) has(text string) bool   { return strings.Contains(text, hookSign) }
func (hooks) blank() string          { return "{}\n" }
func (hooks) empty(text string) bool { return reflect.DeepEqual(decode(text), map[string]any{}) }

func (h hooks) add(text string, added []string) (string, []string, error) {
	root, err := parse(text)
	if err != nil {
		return text, added, err
	}
	if root.kind != '{' {
		return text, added, leave("it is not a JSON object")
	}
	fresh := !h.has(text)
	if fresh {
		added = nil
	} else if rest, err := h.cut(text, added); err != nil || h.has(rest) {
		return text, added, byHand
	}

	after := text
	for _, event := range hookEvents {
		next, piece, err := addHook(after, event)
		if err != nil {
			return text, added, err
		}
		if piece != "" {
			after, added = next, append(added, piece)
		}
	}
	if !fresh {
		return after, added, nil
	}
	if before, err := h.cut(after, added); err != nil || before != text {
		return text, nil, errNotReversible
	}
	return after, added, nil
}

func addHook(text string, event hookEvent) (edited, piece string, err error) {
	root, err := parse(text)
	if err != nil {
		return "", "", err
	}
	i, err := root.child("hooks")
	if err != nil {
		return "", "", err
	}
	if i < 0 {
		edited, piece = root.insert(text, "hooks", map[string][]hookGroup{event.name: {event.group()}})
		return edited, piece, nil
	}
	all := root.items[i]
	if all.kind != '{' {
		return "", "", leave(`its "hooks" is not an object`)
	}
	if i, err = all.child(event.name); err != nil {
		return "", "", err
	}
	if i < 0 {
		edited, piece = all.insert(text, event.name, []hookGroup{event.group()})
		return edited, piece, nil
	}
	groups := all.items[i]
	if groups.kind != '[' {
		return "", "", leave(`its "` + event.name + `" is not a list`)
	}
	if _, _, found := findHook(text, groups, event); found {
		return text, "", nil
	}
	// Last in the list, so a PATH that another hook sets does not hide the shims.
	edited, piece = groups.insert(text, "", event.group())
	return edited, piece, nil
}

// findHook returns the list and the index to cut: himem's whole group, or only its entry
// when a person has put other hooks beside it.
func findHook(text string, groups node, event hookEvent) (list node, index int, found bool) {
	ours, _ := json.Marshal(event.group())
	entry, _ := json.Marshal(event.group().Hooks[0])
	for i, group := range groups.items {
		if reflect.DeepEqual(decode(text[group.start:group.end]), decode(string(ours))) {
			return groups, i, true
		}
		j, err := group.child("hooks")
		if err != nil || j < 0 || len(group.items[j].items) < 2 {
			continue
		}
		for k, item := range group.items[j].items {
			if reflect.DeepEqual(decode(text[item.start:item.end]), decode(string(entry))) {
				return group.items[j], k, true
			}
		}
	}
	return node{}, 0, false
}

func (h hooks) cut(text string, added []string) (string, error) {
	cut, err := cutHooks(text, added)
	if err != nil {
		return text, err
	}
	// Taking out the very pieces that went in restores the spacing too. It is right only
	// when it says the same as the careful cut.
	exact := text
	for i := len(added) - 1; i >= 0; i-- {
		if strings.Count(exact, added[i]) != 1 {
			return cut, nil
		}
		exact = strings.Replace(exact, added[i], "", 1)
	}
	if json.Valid([]byte(exact)) && reflect.DeepEqual(decode(exact), decode(cut)) {
		return exact, nil
	}
	return cut, nil
}

func cutHooks(text string, added []string) (string, error) {
	for _, event := range hookEvents {
		for {
			root, err := parse(text)
			if err != nil {
				return text, err
			}
			i, err := root.child("hooks")
			if err != nil || i < 0 {
				return text, err
			}
			all := root.items[i]
			j, err := all.child(event.name)
			if err != nil {
				return text, err
			}
			if j < 0 {
				break
			}
			if list, k, found := findHook(text, all.items[j], event); found {
				text = list.remove(text, k)
				continue
			}
			if len(all.items[j].items) > 0 || !madeKey(added, event.name) {
				break
			}
			text = all.remove(text, j)
			if len(all.items) == 1 && madeKey(added, "hooks") {
				if root, err = parse(text); err != nil {
					return text, err
				}
				text = root.remove(text, i)
			}
			break
		}
	}
	return text, nil
}

// madeKey reports whether himem put this key into the file, so it may take it out when empty.
func madeKey(added []string, key string) bool {
	for _, piece := range added {
		if strings.HasPrefix(strings.TrimLeft(piece, ", \t\r\n"), `"`+key+`"`) ||
			key != "hooks" && strings.HasPrefix(strings.TrimLeft(piece, ", \t\r\n"), `"hooks"`) && strings.Contains(piece, `"`+key+`"`) {
			return true
		}
	}
	return false
}
