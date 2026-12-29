package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func (m *mac) doctor() (failures []string, err error) {
	m.out.Reset()
	err = m.Doctor()
	for line := range strings.Lines(m.out.String()) {
		if strings.HasPrefix(line, "FAIL") {
			failures = append(failures, line)
		} else if !strings.HasPrefix(line, "ok ") && !strings.HasPrefix(line, "skip ") {
			m.t.Errorf("odd line %q", line)
		}
	}
	return failures, err
}

func TestDoctorIsContentAfterInstall(t *testing.T) {
	t.Parallel()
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

// follow does what a failure tells the person to do. What takes judgment is in hand.
func (m *mac) follow(failure string, hand func(*mac)) {
	m.t.Helper()
	if hand != nil {
		hand(m)
	}
	if strings.Contains(failure, "Move it away") {
		_, path, _ := strings.Cut(failure, "~/")
		path = strings.TrimRight(strings.Fields(path)[0], ":")
		if err := os.Rename(filepath.Join(m.Home, path), filepath.Join(m.t.TempDir(), "away")); err != nil {
			m.t.Fatal(err)
		}
	}
	for _, step := range strings.SplitAfter(failure, "`") {
		switch step {
		case "himem uninstall`":
			m.uninstall()
		case "himem install`":
			m.install()
		}
	}
}

// shell runs the command that begins like this in what doctor said.
func (m *mac) shell(command string) {
	m.t.Helper()
	_, line, ok := strings.Cut(m.out.String(), "`"+command)
	line, _, _ = strings.Cut(line, "`")
	if out, err := exec.Command("/bin/sh", "-c", command+line).CombinedOutput(); !ok || err != nil {
		m.t.Fatalf("%s: %v %s", command+line, err, out)
	}
}

func TestDoctorNamesTheProblemAndTheCure(t *testing.T) {
	t.Parallel()
	edit := func(name string, f func(string) string) func(*mac) {
		return func(m *mac) { m.write(filepath.Join(m.Home, name), f(m.read(name)), 0o644) }
	}
	set := func(name, text string) func(*mac) {
		return func(m *mac) { m.write(filepath.Join(m.Home, name), text, 0o644) }
	}
	before := func(name, text string) func(*mac) {
		return edit(name, func(old string) string { return text + old })
	}
	after := func(name, text string) func(*mac) {
		return edit(name, func(old string) string { return old + text })
	}
	swap := func(name, old, new string) func(*mac) {
		return edit(name, func(text string) string { return strings.Replace(text, old, new, 1) })
	}
	remove := func(name string) func(*mac) {
		return func(m *mac) {
			if err := os.Remove(m.at(name)); err != nil {
				m.t.Fatal(err)
			}
		}
	}
	mode := func(name string, mode os.FileMode) func(*mac) {
		return func(m *mac) {
			if err := os.Chmod(m.at(name), mode); err != nil {
				m.t.Fatal(err)
			}
		}
	}
	replaceOwn := func(name, text string, mode os.FileMode) func(*mac) {
		return func(m *mac) { remove(name)(m); m.write(m.at(name), text, mode) }
	}
	tools := func(m *mac) string { return filepath.Join(filepath.Dir(m.Binary), "../tools") }
	lineFirst := edit(".zshenv", func(text string) string { return zshLine + "\n" + strings.Replace(text, zshLine+"\n", "", 1) })
	lineLast := func(name string) func(*mac) {
		return edit(name, func(text string) string { return strings.Replace(text, zshLine+"\n", "", 1) + zshLine + "\n" })
	}
	zdotdir := func(m *mac, zshenv string) {
		if zshenv == "" {
			m.uninstall()
			_ = os.Remove(m.Home + "/.zshenv")
		} else {
			before(".zshenv", zshenv)(m)
		}
		m.write(m.Home+"/z sh/.zshrc", "", 0o644)
		m.ZshDir = m.Home + "/z sh"
		m.install()
	}
	const early = "path=(/usr/bin $path)\n"
	for name, test := range map[string]struct {
		harm func(*mac)
		want []string // the first failure line, with these parts
		hand func(*mac)
	}{
		"not installed":     {harm: remove("bin/himem"), want: []string{"himem is not installed", "Run `himem install`."}},
		"empty binary":      {harm: replaceOwn("bin/himem", "", 0o755), want: []string{"~/.himem/bin/himem is empty"}},
		"binary mode":       {harm: mode("bin/himem", 0o644), want: []string{"~/.himem/bin/himem", "wrong mode"}},
		"no bell":           {harm: remove("bell"), want: []string{"~/.himem/bell", "missing", "Run `himem install`"}},
		"bell is a file":    {harm: replaceOwn("bell", "", 0o600), want: []string{"~/.himem/bell", "Move it away"}},
		"no record":         {harm: remove(recordName), want: []string{"installed.json is missing or damaged"}},
		"damaged record":    {harm: replaceOwn(recordName, "{", 0o600), want: []string{"installed.json is missing or damaged"}},
		"guard changed":     {harm: replaceOwn("path.zsh", "", 0o600), want: []string{"path.zsh has changed"}},
		"no shim":           {harm: remove("bin/cargo"), want: []string{"no shim for cargo", "`himem install`"}},
		"a file for a shim": {harm: replaceOwn("bin/cargo", "mine", 0o755), want: []string{"~/.himem/bin/cargo is not what himem made", "Move it away"}},
		"tool is gone": {harm: func(m *mac) { _ = os.Remove(tools(m) + "/cargo") },
			want: []string{"a shim is left", "cargo"}},
		"open folder":   {harm: mode(".", 0o755), want: []string{"~/.himem has the wrong mode"}},
		"closed folder": {harm: mode(".", 0), want: []string{"~/.himem has the wrong mode"}},
		"no job":        {harm: func(m *mac) { m.loaded = false }, want: []string{"launchd does not know dev.himem", "System Settings"}},
		"no answer from launchd": {harm: func(m *mac) { m.refuse = "print" }, want: []string{"launchd did not say"},
			hand: func(m *mac) { m.refuse = "" }},
		"plist": {harm: after("Library/LaunchAgents/dev.himem.plist", " "), want: []string{"dev.himem.plist", "Delete that file"},
			hand: func(m *mac) { _ = os.Remove(m.plistPath()) }},
		"settings broken": {harm: after(".claude/settings.json", ","), want: []string{"settings.json", "not valid JSON"},
			hand: set(".claude/settings.json", richSettings)},
		"settings empty": {harm: set(".claude/settings.json", ""), want: []string{"settings.json", "empty", "Put {} in it"},
			hand: set(".claude/settings.json", "{}")},
		"hook edited": {harm: swap(".claude/settings.json", `"timeout": 5`, `"timeout": 9`), want: []string{"settings.json", "not the one himem wrote", "Delete the hooks in it"},
			hand: set(".claude/settings.json", richSettings)},
		"hooks off": {harm: swap(".claude/settings.json", "{", `{"disableAllHooks": true,`), want: []string{"turns all hooks off", "disableAllHooks"},
			hand: swap(".claude/settings.json", `"disableAllHooks": true,`, "")},
		"settings read-only": {harm: func(m *mac) { m.write(m.ClaudeDir+"/settings.json", "{}", 0o444) }, want: []string{"it is read-only", "Run `chmod u+w '"},
			hand: func(m *mac) { m.shell("chmod u+w ") }},
		"settings locked": {harm: func(m *mac) {
			set(".claude/settings.json", "{}")(m)
			_ = unix.Chflags(m.ClaudeDir+"/settings.json", unix.UF_IMMUTABLE)
			m.t.Cleanup(func() { _ = unix.Chflags(m.ClaudeDir+"/settings.json", 0) })
		}, want: []string{"it is locked", "Run `chflags nouchg '"}, hand: func(m *mac) { m.shell("chflags nouchg ") }},
		"settings in a read-only folder": {harm: func(m *mac) {
			set(".claude/settings.json", "{}")(m)
			_ = os.Chmod(m.ClaudeDir, 0o555)
			m.t.Cleanup(func() { _ = os.Chmod(m.ClaudeDir, 0o755) })
		}, want: []string{"its folder is read-only", "Run `chmod u+w '"}, hand: func(m *mac) { m.shell("chmod u+w ") }},
		"no settings in a read-only folder": {harm: func(m *mac) {
			_ = os.Remove(m.ClaudeDir + "/settings.json")
			_ = os.Chmod(m.ClaudeDir, 0o555)
			m.t.Cleanup(func() { _ = os.Chmod(m.ClaudeDir, 0o755) })
		}, want: []string{"its folder is read-only", "Run `chmod u+w '"}, hand: func(m *mac) { m.shell("chmod u+w ") }},
		"settings that deny a change": {harm: func(m *mac) {
			set(".claude/settings.json", "{}")(m)
			_ = exec.Command("/bin/chmod", "+a", "everyone deny delete", m.ClaudeDir+"/settings.json").Run()
		}, want: []string{"its access list", "Run `chmod -N '"}, hand: func(m *mac) { m.shell("chmod -N ") }},
		"settings with a hard link": {harm: func(m *mac) {
			set(".claude/settings.json", "{}")(m)
			_ = os.Link(m.ClaudeDir+"/settings.json", m.Home+"/mine")
		}, want: []string{"several hard links", "Replace it"}, hand: func(m *mac) { _ = os.Remove(m.Home + "/mine") }},
		"a hook under the other event": {harm: edit(".claude/settings.json", func(text string) string { return strings.ReplaceAll(text, "session-start", "subagent-start") }),
			want: []string{"settings.json", "not the one himem wrote"}, hand: set(".claude/settings.json", richSettings)},
		"zshenv ends in &&": {harm: set(".zshenv", "true &&\n"), want: []string{"~/.zshenv", "part of the command above it", "Complete that command"},
			hand: set(".zshenv", "true && true\n")},
		"no RCS": {harm: set(".zprofile", "path=(/usr/bin $path)\nunsetopt RCS\n"), want: []string{"(zsh -lc)", "does not read ~/.zlogin", "`unsetopt RCS`"},
			hand: set(".zprofile", "path=(/usr/bin $path)\n")},
		"unreadable override": {harm: func(m *mac) { m.write(m.CodexDir+"/AGENTS.override.md", "# Mine\n", 0) },
			want: []string{"AGENTS.override.md in place of", "himem cannot"}, hand: func(m *mac) {
				_ = os.Remove(m.CodexDir + "/AGENTS.override.md")
				m.write(m.CodexDir+"/AGENTS.override.md", codexText+"\n", 0o644)
			}},
		"codex text": {harm: set(".codex/AGENTS.md", "# Mine\n"), want: []string{"~/.codex/AGENTS.md lacks", "`himem install`"}},
		"codex override": {harm: set(".codex/AGENTS.override.md", "# Mine\n"), want: []string{"AGENTS.override.md in place of", "Copy"},
			hand: after(".codex/AGENTS.override.md", codexText+"\n")},
		"part of an override": {harm: set(".codex/AGENTS.override.md", codexBegin+"\nmine\n"), want: []string{"lacks the whole himem block"},
			hand: set(".codex/AGENTS.override.md", codexText+"\nmine\n")},
		"zlogin hides": {harm: after(".zlogin", early), want: []string{"(zsh -lc)", "xcodebuild (/usr/bin/xcodebuild)", "last one in ~/.zlogin"}, hand: lineLast(".zlogin")},
		"zshenv hides": {harm: after(".zshenv", early), want: []string{"(zsh -c)", "xcodebuild (/usr/bin/xcodebuild)", "last one in ~/.zshenv"}, hand: lineLast(".zshenv")},
		"return":       {harm: before(".zshenv", "[[ -o interactive ]] || return\n"), want: []string{"a Codex command (zsh -c)", "is in ~/.zshenv, but zsh does not get to it"}, hand: lineFirst},
		"heredoc":      {harm: before(".zshenv", "cat >/dev/null <<EOF\n"), want: []string{"is in ~/.zshenv, but zsh does not get to it", "<<"}, hand: lineFirst},
		"return for OpenCode only": {harm: func(m *mac) {
			m.write(tools(m)+"/opencode", "", 0o755)
			before(".zshenv", "[[ -n $OPENCODE ]] && return\n")(m)
		}, want: []string{"an OpenCode command (zsh -c)", "does not get to it"}, hand: lineFirst},
		"exit": {harm: before(".zshenv", "[[ -n $CODEX_THREAD_ID ]] && exit\n"), want: []string{"no answer", "`exit`"},
			hand: swap(".zshenv", "[[ -n $CODEX_THREAD_ID ]] && exit\n", "")},
		"return after ZDOTDIR": {harm: func(m *mac) { zdotdir(m, "export ZDOTDIR=~/'z sh'\nreturn\n") },
			want: []string{"(zsh -c, without ZDOTDIR)", "is in ~/.zshenv, but"}, hand: lineFirst},
		"ZDOTDIR from elsewhere": {harm: func(m *mac) { zdotdir(m, "") }, want: []string{"without ZDOTDIR", "does not read ~/.zshenv", "Add `export ZDOTDIR='"},
			hand: func(m *mac) {
				_, line, _ := strings.Cut(m.out.String(), "Add `")
				line, _, _ = strings.Cut(line, "` to")
				m.write(m.Home+"/.zshenv", line+"\n", 0o644)
			}},
		"ZDOTDIR not exported": {harm: func(m *mac) { m.write(m.Home+"/z/x", "", 0o644); before(".zshenv", "ZDOTDIR=~/z\n")(m) },
			want: []string{"(zsh -lc)", "does not read ~/.zlogin", "export it"},
			hand: func(m *mac) { before(".zshenv", "export ")(m); m.ZshDir = m.Home + "/z" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, bothAgents)
			m.install()
			test.harm(m)
			t.Cleanup(func() { _ = os.Chmod(m.at(), 0o700) })
			failures, err := m.doctor()
			if len(failures) == 0 || err == nil {
				t.Fatalf("got %v and\n%s", err, &m.out)
			}
			for _, part := range test.want {
				if !strings.Contains(failures[0], part) {
					t.Errorf("%q not in %q", part, failures[0])
				}
			}
			cure := failures[0][strings.LastIndex(failures[0], ". "):]
			for _, failure := range failures[1:] {
				if !strings.HasSuffix(failure, cure) {
					t.Errorf("another failure: %q", failure)
				}
			}
			m.follow(failures[0], test.hand)
			if failures, err := m.doctor(); err != nil {
				t.Errorf("the cure left %q", failures)
			}
		})
	}
}

func TestInstallSaysThatZshDoesNotReachTheLine(t *testing.T) {
	t.Parallel()
	m := newMac(t, map[string]string{".codex/x": "", ".zshenv": "[[ -o interactive ]] || return\n"})
	if out := m.install(); !strings.Contains(out, "Not working yet: a Codex command (zsh -c)") {
		t.Errorf("install said\n%s", out)
	}
}
