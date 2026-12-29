package setup

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
)

// The command is the same on every Mac, so settings.json can be shared between them.
// The last part hides a failure of himem: Claude Code shows the person every hook that fails, and
// for other events than these two, exit code 2 blocks the agent.
const (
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

// hookLists returns the "hooks" of a settings file: a list of hook groups for each event. It is
// nil when the file has none, or none that can be read.
func hookLists(text string) map[string]any {
	var settings struct {
		Hooks map[string]any `json:"hooks"`
	}
	if json.Unmarshal([]byte(text), &settings) != nil {
		return nil
	}
	return settings.Hooks
}

// same reports whether two values say the same, whatever their spacing and escapes.
func same(a any, b string) bool {
	data, _ := json.Marshal(a)
	x, y := jsontext.Value(data), jsontext.Value(b)
	return errors.Join(x.Canonicalize(), y.Canonicalize()) == nil && string(x) == string(y)
}

func currentHooks(text string) bool {
	lists := hookLists(text)
	return !slices.ContainsFunc(hookEvents, func(event hookEvent) bool {
		data, _ := json.Marshal(event.group())
		groups, _ := lists[event.name].([]any)
		return !slices.ContainsFunc(groups, func(group any) bool { return same(group, string(data)) })
	})
}

func hasHooks(text string) bool {
	if lists := hookLists(text); lists != nil { // the hooks only, without escapes
		data, _ := json.Marshal(lists)
		text = string(data)
	} else if jsontext.Value(text).IsValid() {
		return false
	}
	return strings.Contains(text, ".himem/bin/himem")
}

func addHooks(text string) (string, error) {
	open, err := object(text)
	if err != nil {
		return "", err
	}
	for _, event := range hookEvents {
		root := inside(text, open)
		i := member(root, "hooks")
		if i < 0 {
			text = insert(text, open, "hooks", map[string][]hookGroup{event.name: {event.group()}})
			continue
		}
		if text[root[i].at] != '{' {
			return "", leave{`its "hooks" is not an object`, "Correct it"}
		}
		lists := inside(text, root[i].at)
		if j := member(lists, event.name); j < 0 {
			text = insert(text, root[i].at, event.name, []hookGroup{event.group()})
		} else if text[lists[j].at] != '[' {
			return "", leave{`its "` + event.name + `" is not a list`, "Correct it"}
		} else {
			// Last in the list, so a PATH that another hook sets does not hide the shims.
			text = insert(text, lists[j].at, "", event.group())
		}
	}
	return text, nil
}

// cutHooks removes the hook groups that e added, however the file is written now, and the keys
// that e brought if nothing else is in them.
func cutHooks(text string, e entry) (string, error) {
	open, err := object(text)
	if err != nil {
		return text, err
	}
	rest, before := text, hookLists(string(e.Before))
	for event, list := range hookLists(string(e.After)) {
		old, had := before[event].([]any)
		groups, _ := list.([]any)
		root := inside(rest, open)
		i := member(root, "hooks")
		if len(groups) == len(old) || i < 0 || rest[root[i].at] != '{' {
			continue
		}
		lists := inside(rest, root[i].at)
		j := member(lists, event)
		if j < 0 || rest[lists[j].at] != '[' {
			continue
		}
		var found []int
		now := inside(rest, lists[j].at)
		for k, group := range now {
			if same(groups[len(groups)-1], rest[group.at:group.end]) {
				found = append(found, k)
			}
		}
		switch {
		case len(found) > 1:
			return text, twice
		case len(found) == 0:
		case len(now) > 1 || had:
			rest = remove(rest, lists[j].at, found[0])
		case len(lists) > 1 || before != nil:
			rest = remove(rest, root[i].at, j)
		default:
			rest = remove(rest, open, i)
		}
	}
	return rest, nil
}
