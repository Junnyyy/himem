package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (m *mac) doctor() (failures []string, err error) {
	m.out.Reset()
	err = m.Doctor()
	for line := range strings.Lines(m.out.String()) {
		if strings.HasPrefix(line, "FAIL") {
			failures = append(failures, line)
		} else if !strings.HasPrefix(line, "ok ") {
			m.t.Errorf("odd line %q", line)
		}
	}
	return failures, err
}

func TestDoctorIsContentAfterInstall(t *testing.T) {
	for name, files := range map[string]map[string]string{"empty": nil, "both agents": bothAgents} {
		m := newMac(t, files)
		m.install()
		before := m.tree()
		if failures, err := m.doctor(); err != nil || len(failures) > 0 {
			t.Errorf("%s: %v\n%s", name, err, &m.out)
		}
		m.same("doctor", before)
	}
}

func TestDoctorNamesTheProblemAndTheCure(t *testing.T) {
	appendTo := func(name, text string) func(*mac) {
		return func(m *mac) { m.write(filepath.Join(m.Home, name), m.read(name)+text, 0o644) }
	}
	remove := func(name string) func(*mac) {
		return func(m *mac) {
			if err := os.Remove(m.at(name)); err != nil {
				m.t.Fatal(err)
			}
		}
	}
	const early = "path=(/usr/bin $path)\n"
	for name, test := range map[string]struct {
		harm func(*mac)
		want []string // one failure line, with these parts
	}{
		"not installed":   {remove("bin/himem"), []string{"himem is not installed", "Run `himem install`."}},
		"no bell":         {remove("bell"), []string{"~/.himem/bell", "missing", "`himem uninstall`"}},
		"no shim":         {remove("bin/cargo"), []string{"no shim for cargo", "`himem install`"}},
		"open folder":     {func(m *mac) { _ = os.Chmod(m.at(), 0o755) }, []string{"wrong mode", "chmod 700"}},
		"no job":          {func(m *mac) { m.loaded = false }, []string{"launchd does not know dev.himem", "System Settings"}},
		"plist":           {appendTo("Library/LaunchAgents/dev.himem.plist", " "), []string{"dev.himem.plist", "changed"}},
		"settings broken": {appendTo(".claude/settings.json", ","), []string{"settings.json", "not valid JSON"}},
		"hooks off": {func(m *mac) {
			m.write(m.ClaudeDir+"/settings.json", strings.Replace(m.read(".claude/settings.json"), "{", `{"disableAllHooks": true,`, 1), 0o644)
		}, []string{"turns all hooks off", "disableAllHooks"}},
		"codex text":     {func(m *mac) { m.write(m.CodexDir+"/AGENTS.md", "# Mine\n", 0o644) }, []string{"~/.codex/AGENTS.md lacks", "`himem install`"}},
		"codex override": {func(m *mac) { m.write(m.CodexDir+"/AGENTS.override.md", "# Mine\n", 0o644) }, []string{"AGENTS.override.md in place of", "Copy"}},
		"zlogin hides":   {appendTo(".zlogin", early), []string{"(zsh -lc)", "xcodebuild (/usr/bin/xcodebuild)", "last one in ~/.zlogin"}},
		"zshenv hides":   {appendTo(".zshenv", early), []string{"(zsh -c)", "xcodebuild (/usr/bin/xcodebuild)", "last one in ~/.zshenv"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, bothAgents)
			m.install()
			test.harm(m)
			failures, err := m.doctor()
			if len(failures) != 1 || err == nil || err.Error() != "1 check failed" {
				t.Fatalf("got %v and\n%s", err, &m.out)
			}
			for _, part := range test.want {
				if !strings.Contains(failures[0], part) {
					t.Errorf("%q not in %q", part, failures[0])
				}
			}
		})
	}
}
