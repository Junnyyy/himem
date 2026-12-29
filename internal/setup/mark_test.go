package setup

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
)

const richSettings = `{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "zeta": 12345678901234567890,
  "alpha": {"b": 1.10, "a": [1,2 , 3]},
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command", "command": "say \"{done}\" && true" } ] }
    ],
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          { "type": "command", "command": "~/bin/mine <x> & y" }
        ]
      }
    ]
  },
  "permissions": { "allow": ["Bash(himem status)", "Read(~/.himem/bin/himem)"] },
  "unknown key é": null
}
`

var settingsFiles = map[string]string{
	"empty object":     "{}",
	"spaced empty":     "{ }\n",
	"open empty":       "{\n}\n",
	"rich":             richSettings,
	"no last newline":  strings.TrimSuffix(richSettings, "\n"),
	"crlf":             strings.ReplaceAll(richSettings, "\n", "\r\n"),
	"tabs":             strings.ReplaceAll(richSettings, "  ", "\t"),
	"minified":         `{"model":"opus","hooks":{"Stop":[]}}`,
	"minified, hooks":  `{"hooks":{"SessionStart":[{"hooks":[]}],"SubagentStart":[]}}`,
	"empty hooks":      "{\n    \"hooks\": {},\n    \"model\": \"opus\"\n}\n",
	"empty lists":      "{\n  \"hooks\": {\n    \"SubagentStart\": [],\n    \"SessionStart\": [ ]\n  }\n}",
	"stray return":     "{\n\r \"a\": {\n\r}, \"hooks\": {\n\r\"SessionStart\": [\n\r]}}",
	"leading newline":  "\n\n{\n\t\"a\": 1}\n\n",
	"hooks at the end": "{\"a\": 1,\n \"hooks\": {\"Stop\": [\n{}]}}",
}

// added returns text with today's entry and the entry that the record would hold.
func added(t *testing.T, m mark, text string) (after string, e entry) {
	t.Helper()
	after, err := m.add(text)
	if err != nil {
		t.Fatalf("add: %v\n%s", err, text)
	}
	if !m.has(after) || !m.current(after) {
		t.Fatalf("no entry in\n%s", after)
	}
	return after, entry{Existed: true, Before: []byte(text), After: []byte(after)}
}

func hooksMark() mark { return Config{}.mark("claude") }

func sameJSON(a, b string) bool { return same(jsontext.Value(a), b) }

func TestHooksKeepEverythingElse(t *testing.T) {
	t.Parallel()
	for name, text := range settingsFiles {
		t.Run(name, func(t *testing.T) {
			after, e := added(t, hooksMark(), text)
			for _, event := range []string{"SessionStart", "SubagentStart"} {
				if n := countOurs(t, after, event); n != 1 {
					t.Errorf("%d himem hooks for %s in\n%s", n, event, after)
				}
			}
			if strings.Contains(text, "\r\n") && strings.Count(after, "\n") != strings.Count(after, "\r\n") {
				t.Errorf("mixed line ends in %q", after)
			}

			// Claude Code writes the whole file again when a setting changes.
			var wide, narrow bytes.Buffer
			if err := errorsOf(json.Indent(&wide, []byte(after), "", "      "), json.Compact(&narrow, []byte(after))); err != nil {
				t.Fatal(err)
			}
			for _, again := range []string{after, wide.String(), narrow.String()} {
				if back, err := cutHooks(again, e); err != nil || !sameJSON(back, text) {
					t.Errorf("after a rewrite, cut gave %s, %v", back, err)
				}
			}
		})
	}
}

func errorsOf(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func countOurs(t *testing.T, text, event string) (n int) {
	t.Helper()
	var settings struct {
		Hooks map[string][]struct{ Hooks []hookEntry }
	}
	if err := json.Unmarshal([]byte(text), &settings); err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	for _, group := range settings.Hooks[event] {
		for _, hook := range group.Hooks {
			if strings.HasPrefix(hook.Command, hookCommand) && strings.HasSuffix(hook.Command, "|| exit 0") {
				n++
			}
		}
	}
	return n
}

func TestHooksMatchTheStyleOfTheFile(t *testing.T) {
	t.Parallel()
	after, _ := added(t, hooksMark(), "{\n    \"model\": \"opus\"\n}\n")
	want := `{
    "model": "opus",
    "hooks": {
        "SessionStart": [
            {
                "hooks": [
                    {
                        "type": "command",
                        "command": "\"$HOME/.himem/bin/himem\" hook claude session-start || exit 0",
                        "timeout": 5
                    }
                ]
            }
        ],
        "SubagentStart": [
            {
                "hooks": [
                    {
                        "type": "command",
                        "command": "\"$HOME/.himem/bin/himem\" hook claude subagent-start || exit 0",
                        "timeout": 5
                    }
                ]
            }
        ]
    }
}
`
	if after != want {
		t.Errorf("got\n%s\nwant\n%s", after, want)
	}
}

func TestSettingsThatAreLeftAlone(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"nothing":        "",
		"comments":       "{\n  // mine\n  \"a\": 1\n}",
		"trailing comma": `{"a": 1,}`,
		"byte order":     "\ufeff{}",
		"a list":         "[]",
		"null":           "null",
		"two objects":    "{} {}",
		"hooks list":     `{"hooks": []}`,
		"event object":   `{"hooks": {"SessionStart": {}}}`,
		"hooks twice":    `{"hooks": {}, "hooks": {}}`,
		"another twice":  `{"a": 1, "a": 2}`,
		"not UTF-8":      "{\"a\": \"\xff\"}",
	} {
		if after, err := addHooks(text); !errors.As(err, new(leave)) {
			t.Errorf("%s: got %q, %v", name, after, err)
		}
	}
}

func TestPersonChangedSettingsAfterInstall(t *testing.T) {
	t.Parallel()
	after, e := added(t, hooksMark(), "{\n  \"model\": \"opus\"\n}\n")
	const group = `{"hooks":[{"type":"command","command":"mine"}]}`
	var ours struct{ Hooks map[string][]jsontext.Value }
	if err := json.Unmarshal([]byte(after), &ours); err != nil {
		t.Fatal(err)
	}
	start, sub := string(ours.Hooks["SessionStart"][0]), string(ours.Hooks["SubagentStart"][0])
	settings := func(start, sub string) string {
		return `{"model": "opus", "hooks": {"SessionStart": ` + start + `, "SubagentStart": ` + sub + `}}`
	}
	for name, test := range map[string]struct{ text, want string }{
		"another event":      {`{"hooks": {"SessionStart": [` + start + `], "Stop": [], "SubagentStart": [` + sub + `]}}`, `{"hooks": {"Stop": []}}`},
		"groups beside ours": {settings("["+group+","+start+"]", "["+sub+", "+group+"]"), settings("["+group+"]", "["+group+"]")},
		"ours in the middle": {settings("["+group+","+start+","+group+"]", "["+sub+"]"), `{"model": "opus", "hooks": {"SessionStart": [` + group + `,` + group + `]}}`},
		"a hook in ours":     {settings(strings.Replace(start, `"hooks": [`, `"hooks": ["mine",`, 1), "[]"), "SAME"},
		"another timeout":    {settings("["+strings.Replace(start, ": 5", ": 9", 1)+"]", "[]"), "SAME"},
		"a matcher":          {settings("["+strings.Replace(start, `"hooks"`, `"matcher": "startup", "hooks"`, 1)+"]", "[]"), "SAME"},
		"under other event":  {settings("["+sub+"]", "[]"), "SAME"},
		"the lists emptied":  {settings("[]", "[]"), "SAME"},
		"a text":             {settings(`"mine"`, "0"), "SAME"},
		"an object":          {settings(`{"x": `+start+`}`, "null"), "SAME"},
		"no hooks":           {`{"hooks": 7}`, "SAME"},
		"ours twice":         {settings("["+start+","+start+"]", "["+sub+"]"), "SAME"},
	} {
		if test.want == "SAME" {
			test.want = test.text
		}
		if back, err := cutHooks(test.text, e); !sameJSON(back, test.want) || (err != nil) != (name == "ours twice") {
			t.Errorf("%s: got %s, %v", name, back, err)
		}
	}
}

func FuzzHooks(f *testing.F) {
	for _, text := range settingsFiles {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		after, err := addHooks(text)
		if err != nil || hasHooks(text) {
			return
		}
		back, err := cutHooks(after, entry{Before: []byte(text), After: []byte(after)})
		if err != nil || !sameJSON(back, text) || !currentHooks(after) {
			t.Fatalf("%q became %q and then %q, %v", text, after, back, err)
		}
	})
}

func TestBlocksKeepEverythingElse(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"nothing":         "",
		"one line":        "export A=1\n",
		"no last newline": "export A=1",
		"crlf":            "a\r\nb\r\n",
		"crlf, no end":    "a\r\nb",
		"blank lines":     "\n\na\n\n\n",
	} {
		for kind, m := range map[string]mark{"zsh": zshMark, "codex": codexMark} {
			t.Run(kind+" "+name, func(t *testing.T) {
				after, e := added(t, m, text)
				if !strings.HasPrefix(after, text) || !strings.HasSuffix(after, newline(text)) {
					t.Errorf("got %q", after)
				}
				back, err := m.cut(after+"mine\n", e)
				if err != nil || !strings.HasSuffix(back, "mine\n") || !strings.HasPrefix(back, text) || m.has(back) {
					t.Errorf("a line added later: got %q, %v", back, err)
				}
			})
		}
	}
}

func TestZshWouldReadTheLineWithTheOneAbove(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"a &&\n", "a ||", "a && # mine\n\n", "a |\n", "alias a=b \\", "a \\\n", "if true; then\n", "for x in a b\n", "repeat 3\n",
		"f()\n", "function f\n", "echo 'open\n", "x=$(\n", "cat <<E\n", "{\n", "}\n",
	} {
		if after, err := zshMark.add(text); !errors.As(err, new(leave)) {
			t.Errorf("%q: got %q, %v", text, after, err)
		}
		if _, err := zshMark.cut(strings.TrimSuffix(text, "\n")+"\n"+zshLine+"\n", entry{After: []byte(zshLine + "\n")}); !errors.As(err, new(leave)) {
			t.Errorf("%q: cut gave %v", text, err)
		}
	}
	for _, text := range []string{"# a &&\n", "a &\n", "f() { a }\n", "cat <<E\nx\nE\n", "a \\\\\n", "x=(\n  a\n)\n", "exit\n", "print 'a\nb'\n"} {
		if _, err := zshMark.add(text); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}
