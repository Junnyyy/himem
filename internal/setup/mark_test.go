package setup

import (
	"bytes"
	"encoding/json"
	"reflect"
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
	"repeated key":     `{"a": 1, "a": 2}`,
	"leading newline":  "\n\n{\n\t\"a\": 1}\n\n",
	"hooks at the end": "{\"a\": 1,\n \"hooks\": {\"Stop\": [\n{}]}}",
}

func reversible(t *testing.T, m mark, text string) (after string, known []version) {
	t.Helper()
	after, added, err := m.add(text, nil)
	known = []version{added}
	if err != nil {
		t.Fatalf("add: %v\n%s", err, text)
	}
	if !m.has(after) {
		t.Fatalf("no entry in\n%s", after)
	}
	if again, _, err := m.add(after, known); err != nil || again != after {
		t.Errorf("a second add changed the file: %v\n%s", err, again)
	}
	if back, err := m.cut(after, known); err != nil || back != text {
		t.Errorf("cut gave %q, %v; want %q", back, err, text)
	}
	return after, known
}

func TestHooksKeepEverythingElse(t *testing.T) {
	for name, text := range settingsFiles {
		t.Run(name, func(t *testing.T) {
			after, added := reversible(t, hooks{}, text)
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
			for _, again := range []string{wide.String(), narrow.String()} {
				back, err := hooks{}.cut(again, added)
				if err != nil || !reflect.DeepEqual(decode(back), decode(text)) {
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
	after, _ := reversible(t, hooks{}, "{\n    \"model\": \"opus\"\n}\n")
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
	for name, text := range map[string]string{
		"nothing":        "",
		"comments":       "{\n  // mine\n  \"a\": 1\n}",
		"trailing comma": `{"a": 1,}`,
		"byte order":     "\ufeff{}",
		"a list":         "[]",
		"null":           "null",
		"hooks list":     `{"hooks": []}`,
		"event object":   `{"hooks": {"SessionStart": {}}}`,
		"hooks twice":    `{"hooks": {}, "hooks": {}}`,
	} {
		after, _, err := hooks{}.add(text, nil)
		if _, ok := err.(leave); !ok || after != text {
			t.Errorf("%s: got %q, %v", name, after, err)
		}
	}
}

func TestPersonChangedSettingsAfterInstall(t *testing.T) {
	after, added := reversible(t, hooks{}, "{\n  \"model\": \"opus\"\n}\n")
	swap := func(old, new string) string {
		t.Helper()
		if !strings.Contains(after, old) {
			t.Fatalf("%q not in\n%s", old, after)
		}
		return strings.Replace(after, old, new, 1)
	}

	t.Run("another event stays", func(t *testing.T) {
		text := swap("  }\n}\n", "  ,\"Stop\": [{\"hooks\": []}]}\n}\n")
		back, err := hooks{}.cut(text, added)
		want := map[string]any{"model": "opus", "hooks": map[string]any{"Stop": []any{map[string]any{"hooks": []any{}}}}}
		if err != nil || !reflect.DeepEqual(decode(back), want) {
			t.Errorf("got %s, %v", back, err)
		}
	})
	t.Run("a hook beside ours stays", func(t *testing.T) {
		text := swap(`"timeout": 5
          }`, `"timeout": 5
          }, {"type": "command", "command": "mine"}`)
		back, err := hooks{}.cut(text, added)
		if err != nil || (hooks{}).has(back) || !strings.Contains(back, `"mine"`) || !json.Valid([]byte(back)) {
			t.Errorf("got %s, %v", back, err)
		}
	})
	for name, text := range map[string]string{
		"timeout": swap(`"timeout": 5`, `"timeout": 9`),
		"matcher": swap(`"hooks": [`, `"matcher": "startup", "hooks": [`),
		"command": swap("session-start ||", "session-start --mine ||"),
	} {
		t.Run("edited "+name+" stays", func(t *testing.T) {
			if again, _, err := (hooks{}).add(text, added); err != byHand || again != text {
				t.Errorf("add gave %v", err)
			}
			back, err := hooks{}.cut(text, added)
			if err != nil || countOurs(t, back, "SessionStart")+strings.Count(back, "--mine") == 0 || countOurs(t, back, "SubagentStart") != 0 {
				t.Errorf("got %s, %v", back, err)
			}
		})
	}
}

func TestAnOlderHookIsFoundAfterARewrite(t *testing.T) {
	for name, text := range settingsFiles {
		after, known := reversible(t, hooks{}, text)
		old := strings.NewReplacer(`"timeout": 5`, `"timeout": 3`, `"timeout":5`, `"timeout":3`).Replace
		for i, piece := range known[0] {
			known[0][i] = old(piece)
		}
		var again bytes.Buffer
		if err := json.Indent(&again, []byte(old(after)), "", "      "); err != nil {
			t.Fatal(err)
		}
		if back, err := (hooks{}).cut(again.String(), known); err != nil || !reflect.DeepEqual(decode(back), decode(text)) {
			t.Errorf("%s: cut gave %s, %v", name, back, err)
		}
		if newer, _, err := (hooks{}).add(again.String(), known); err != nil || strings.Contains(newer, `"timeout": 3`) || countOurs(t, newer, "SessionStart") != 1 {
			t.Errorf("%s: add gave %s, %v", name, newer, err)
		}
	}
}

func TestSettingsOfAnotherShapeStay(t *testing.T) {
	_, known := reversible(t, hooks{}, "{}")
	ours, _ := json.Marshal([]hookGroup{hookEvents[0].group()})
	for _, value := range []string{
		`"mine"`, `{}`, `null`, `0`,
		`{"hooks":[{"type":"command","command":"mine"}]}`,
		strings.Replace(string(ours), `{"hooks":[`, `{"hooks":["mine"],"hooks":[`, 1),
		strings.Replace(string(ours), `"timeout"`, `"command":"mine","timeout"`, 1),
	} {
		text := `{"hooks":{"SessionStart":` + value + `}}`
		if back, err := (hooks{}).cut(text, known); err != nil || back != text {
			t.Errorf("%s became %s, %v", text, back, err)
		}
	}
}

func FuzzHooksAreReversible(f *testing.F) {
	for _, text := range settingsFiles {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		after, added, err := hooks{}.add(text, nil)
		if err == errNotReversible {
			t.Fatalf("not reversible: %q", text)
		}
		if err != nil || hooks.has(hooks{}, text) {
			return
		}
		if back, err := (hooks{}).cut(after, []version{added}); err != nil || back != text {
			t.Fatalf("%q became %q, %v", text, back, err)
		}
	})
}

func TestBlocksKeepEverythingElse(t *testing.T) {
	for name, text := range map[string]string{
		"nothing":         "",
		"one line":        "export A=1\n",
		"no last newline": "export A=1",
		"crlf":            "a\r\nb\r\n",
		"crlf, no end":    "a\r\nb",
		"blank lines":     "\n\na\n\n\n",
	} {
		for kind, m := range map[string]block{"zsh": {text: zshLine, sign: zshMark.sign}, "codex": codexMark} {
			t.Run(kind+" "+name, func(t *testing.T) {
				after, added := reversible(t, m, text)
				if !strings.HasPrefix(after, text) || !strings.HasSuffix(after, newline(text)) {
					t.Errorf("got %q", after)
				}
				back, err := m.cut(after+"mine\n", added)
				if err != nil || !strings.HasSuffix(back, "mine\n") || !strings.HasPrefix(back, text) || m.has(back) {
					t.Errorf("a line added later: got %q, %v", back, err)
				}
				if back, err := m.cut(after, nil); err != nil || m.has(back) || !strings.HasPrefix(back, text) {
					t.Errorf("without a record: got %q, %v", back, err)
				}
			})
		}
	}
}

func TestNewVersionReplacesItsOwnBlock(t *testing.T) {
	old := block{text: "<!-- himem:begin -->\nold text\n<!-- himem:end -->", sign: codexMark.sign}
	text, added, err := old.add("# Mine", nil)
	if err != nil {
		t.Fatal(err)
	}
	text += "# More\n"
	known := []version{added}
	after, added, err := codexMark.add(text, known)
	if err != nil || strings.Contains(after, "old text") || !strings.HasSuffix(after, "# More\n") {
		t.Fatalf("got %q, %v", after, err)
	}
	if back, _ := codexMark.cut(after, append(known, added)); back != "# Mine\n# More\n" {
		t.Errorf("got %q", back)
	}

	edited := strings.Replace(text, "old text", "my text", 1)
	if after, _, err := codexMark.add(edited, known); err != byHand || after != edited {
		t.Errorf("an edited block: got %q, %v", after, err)
	}
}

func TestAPersonsPrefixKeepsTheLine(t *testing.T) {
	for _, text := range []string{"", "export A=1\n", "export A=1"} {
		after, added := reversible(t, zshMark, text)
		edited := strings.Replace(after, zshLine, "[[ -n $OPENCODE ]] && "+zshLine, 1)
		if back, err := zshMark.cut(edited, added); err != nil || back != edited {
			t.Errorf("cut gave %q, %v; want %q", back, err, edited)
		}
	}
}

func TestDotfileThatWouldSwallowTheLine(t *testing.T) {
	for _, text := range []string{"alias a=b \\", "if true; then\n", "echo 'open\n"} {
		if after, _, err := zshMark.add(text, nil); err == nil || after != text {
			t.Errorf("%q: got %q, %v", text, after, err)
		}
	}
}
