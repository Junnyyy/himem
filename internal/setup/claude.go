package setup

import (
	"encoding/json"
	"reflect"
	"slices"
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

func (h hooks) add(text string, known []version) (string, version, error) {
	root, err := parse(text)
	if err != nil {
		return text, nil, err
	}
	if root.kind != '{' {
		return text, nil, leave("it is not a JSON object")
	}
	if h.current(root, text) {
		return text, nil, nil
	}
	clean, err := h.cut(text, known)
	if err != nil {
		return text, nil, err
	}
	if h.has(clean) {
		return text, nil, byHand
	}
	after, added := clean, version(nil)
	for _, event := range hookEvents {
		next, piece, err := addHook(after, event)
		if err != nil {
			return text, nil, err
		}
		after, added = next, append(added, piece)
	}
	if before, err := h.cut(after, []version{added}); err != nil || before != clean {
		return text, nil, errNotReversible
	}
	return after, added, nil
}

// current reports whether both events hold today's hook.
func (hooks) current(root node, text string) bool {
	ours := oursIn(nil)
	for _, event := range hookEvents {
		groups, ok := root.path("hooks", event.name)
		if !ok {
			return false
		}
		if _, _, found := ours.find(text, groups); !found {
			return false
		}
	}
	return true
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
	// Last in the list, so a PATH that another hook sets does not hide the shims.
	edited, piece = groups.insert(text, "", event.group())
	return edited, piece, nil
}

// ours is what himem has put into a settings file: hook groups, and keys to hold them.
type ours struct {
	groups []any
	keys   []string
}

// oursIn reads the pieces of every recorded version. Today's hooks are known without a record.
func oursIn(known []version) ours {
	var o ours
	for _, event := range hookEvents {
		data, _ := json.Marshal(event.group())
		o.groups = append(o.groups, decode(string(data)))
	}
	for _, piece := range slices.Concat(known...) {
		// A piece is a group, or a group below one or two keys.
		body := strings.TrimLeft(piece, ", \t\r\n")
		if !strings.HasPrefix(body, "{") {
			body = "{" + body + "}"
		}
		if root, err := parse(body); err == nil {
			o.learn(body, root)
		}
	}
	return o
}

func (o *ours) learn(text string, n node) {
	if i, err := n.child("hooks"); err == nil && i >= 0 && n.items[i].kind == '[' && len(n.items[i].items) > 0 {
		o.groups = append(o.groups, decode(text[n.start:n.end]))
		return
	}
	o.keys = append(o.keys, n.keys...)
	for _, item := range n.items {
		o.learn(text, item)
	}
}

// find returns the list and the index to cut: himem's whole group, or only its entry when a
// person has put other hooks beside it.
func (o ours) find(text string, groups node) (list node, index int, found bool) {
	is := func(n node, ours any) bool {
		return !n.repeats() && reflect.DeepEqual(decode(text[n.start:n.end]), ours)
	}
	for i, group := range groups.items {
		for _, known := range o.groups {
			if is(group, known) {
				return groups, i, true
			}
			entries, ok := group.path("hooks")
			if !ok || len(entries.items) < 2 {
				continue
			}
			for k, entry := range entries.items {
				if is(entry, known.(map[string]any)["hooks"].([]any)[0]) {
					return entries, k, true
				}
			}
		}
	}
	return node{}, 0, false
}

func (h hooks) cut(text string, known []version) (string, error) {
	cut, err := cutHooks(text, oursIn(known))
	if err != nil {
		return text, err
	}
	// Taking out the very pieces that went in restores the spacing too. It is right only
	// when it says the same as the careful cut.
	for _, added := range known {
		if exact, ok := without(text, added); ok && json.Valid([]byte(exact)) && reflect.DeepEqual(decode(exact), decode(cut)) {
			return exact, nil
		}
	}
	return cut, nil
}

func without(text string, added version) (string, bool) {
	for _, piece := range slices.Backward(added) {
		if strings.Count(text, piece) != 1 {
			return "", false
		}
		text = strings.Replace(text, piece, "", 1)
	}
	return text, true
}

func cutHooks(text string, ours ours) (string, error) {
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
			if j < 0 || all.items[j].kind != '[' {
				break
			}
			if list, k, found := ours.find(text, all.items[j]); found {
				text = list.remove(text, k)
				continue
			}
			if len(all.items[j].items) > 0 || !slices.Contains(ours.keys, event.name) {
				break
			}
			text = all.remove(text, j)
			if len(all.items) == 1 && slices.Contains(ours.keys, "hooks") {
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
