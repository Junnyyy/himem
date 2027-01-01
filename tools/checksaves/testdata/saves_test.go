package setup

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type scenario struct {
	command      string
	existed      bool
	writes       string
	minPositions int
}

func TestEditorSaves(t *testing.T) {
	cases := []scenario{
		{"install", false, "unix.RenamexNp", 7},
		{"install", true, "os.Rename", 19},
		{"upgrade", false, "os.Remove unix.RenamexNp", 21},
		{"upgrade", true, "os.Rename os.Rename", 30},
		{"uninstall", false, "os.Remove", 16},
		{"uninstall", true, "os.Rename", 17},
	}
	finished, checked, lost := 0, 0, 0
	for _, s := range cases {
		origin := "initially absent"
		if s.existed {
			origin = "existing file"
		}
		t.Run(s.command+"/"+origin, func(t *testing.T) {
			control := s.withoutSave(t)
			if len(control) < s.minPositions {
				t.Errorf("coverage fell to %d save positions, want at least %d: %v", len(control), s.minPositions, control)
			}
			for i := range control {
				r := s.run(t, i)
				if i >= len(r.trace) || !slices.Equal(r.trace[:i+1], control[:i+1]) {
					t.Fatalf("could not replay step %d: saw %v, want %v", i+1, r.trace, control)
				}
				if problem := r.checkSave(t); problem != "" {
					t.Errorf("save before step %d (%s): %s, setup returned %v", i+1, control[i], problem, r.err)
					lost++
				} else if r.err != nil && !r.stoppedOnChange() {
					t.Errorf("save before step %d (%s) survived, but setup failed: %v", i+1, control[i], r.err)
				}
				checked++
			}
			finished++
		})
	}
	if checked == 0 || finished != len(cases) {
		t.Fatalf("incomplete check: finished %d of %d cases", finished, len(cases))
	}
	t.Logf("%d save positions checked, %d lost saves", checked, lost)
}

func (s scenario) withoutSave(t *testing.T) []string {
	r := s.run(t, -1)
	if r.err != nil {
		t.Fatal(r.err)
	}
	var writes []string
	for _, op := range r.trace {
		switch op {
		case "os.Rename", "os.Remove", "unix.RenamexNp":
			writes = append(writes, op)
		}
	}
	read := "os.ReadFile"
	if s.command == "install" && !s.existed {
		read = "os.Stat"
	}
	if !slices.Contains(r.trace, read) || strings.Join(writes, " ") != s.writes {
		t.Fatalf("check the overlay: saw %v, want %s and %s", r.trace, read, s.writes)
	}
	return r.trace
}

type result struct {
	trace    []string
	settings string
	err      error
}

func (s scenario) run(t *testing.T, saveAt int) result {
	files := map[string]string{".claude/other": ""}
	if s.existed {
		files[".claude/settings.json"] = `{"model":"old"}`
	}
	m := newMac(t, files)
	m.Label = "dev.himem.lab.checksaves"
	if s.command != "install" {
		m.install()
	}
	if s.command == "upgrade" {
		m.age(older)
	}
	settings := filepath.Join(m.ClaudeDir, "settings.json")
	editor := settings + ".editor"
	m.write(editor, `{"model":"saved"}`, 0o600)

	var trace []string
	original := beforeFileOp
	defer func() { beforeFileOp = original }()
	beforeFileOp = func(op, path string) string {
		if path == settings {
			if len(trace) == saveAt {
				if err := os.Rename(editor, settings); err != nil {
					t.Fatal(err)
				}
			}
			trace = append(trace, op)
		}
		return path
	}
	run := m.Install
	if s.command == "uninstall" {
		run = m.Uninstall
	}
	err := run()
	beforeFileOp("done", settings)
	return result{trace, settings, err}
}

func (r result) stoppedOnChange() bool {
	return strings.Contains(r.err.Error(), r.settings+" changed while himem was working") ||
		errors.Is(r.err, os.ErrExist) && strings.Contains(r.err.Error(), r.settings)
}

func (r result) checkSave(t *testing.T) string {
	data, err := os.ReadFile(r.settings)
	if errors.Is(err, os.ErrNotExist) {
		return "settings.json disappeared"
	}
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		return fmt.Sprintf("invalid settings.json: %v", err)
	}
	if got.Model != "saved" {
		return fmt.Sprintf("model is %q, want %q", got.Model, "saved")
	}
	return ""
}
