package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// mac is a throwaway home folder and a launchd that only remembers.
type mac struct {
	Config
	t         *testing.T
	out       bytes.Buffer
	loaded    bool
	refuse    string // launchctl subcommand that fails
	onBootout func()
}

func newMac(t *testing.T, files map[string]string) *mac {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "ho me [x]*'s")
	m := &mac{t: t}
	m.Config = Config{
		Home: home, ClaudeDir: home + "/.claude", CodexDir: home + "/.codex", ZshDir: home,
		Label: "dev.himem", Binary: base + "/build/himem",
		Tools: []string{"cargo", "go", "xcodebuild", "himem-test-absent"},
		Path:  base + "/tools:/usr/bin:/bin", Launchctl: m.launchctl, Out: &m.out,
	}
	m.write(base+"/tools/cargo", "#!/bin/sh\n", 0o755)
	m.write(base+"/tools/go", "#!/bin/sh\n", 0o755)
	m.write(m.Binary, "himem, first version", 0o755)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		m.write(filepath.Join(home, name), text, 0o644)
	}
	return m
}

func (m *mac) write(path, text string, mode fs.FileMode) {
	m.t.Helper()
	if err := errorsOf(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), mode), os.Chmod(path, mode)); err != nil {
		m.t.Fatal(err)
	}
}

type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitCode) ExitCode() int { return int(e) }

func (m *mac) launchctl(args ...string) (string, error) {
	job := fmt.Sprintf("gui/%d/%s", os.Getuid(), m.Label)
	switch {
	case args[0] == m.refuse:
		return "refused", exitCode(5)
	case args[0] == "bootstrap" && !m.loaded:
		if _, err := os.Stat(args[2]); err != nil {
			return "", err
		}
		m.loaded = true
	case args[0] == "bootout" && m.loaded && args[1] == job:
		m.loaded = false
		if m.onBootout != nil {
			m.onBootout()
		}
	case args[0] == "print" && m.loaded && args[1] == job:
	default:
		return "Could not find service", exitCode(notFound)
	}
	return "", nil
}

func (m *mac) install() string {
	m.t.Helper()
	m.out.Reset()
	if err := m.Install(); err != nil {
		m.t.Fatalf("install: %v\n%s", err, &m.out)
	}
	return m.out.String()
}

func (m *mac) uninstall() string {
	m.t.Helper()
	m.out.Reset()
	if err := m.Uninstall(); err != nil {
		m.t.Fatalf("uninstall: %v\n%s", err, &m.out)
	}
	return m.out.String()
}

func (m *mac) read(name string) string {
	m.t.Helper()
	data, err := os.ReadFile(filepath.Join(m.Home, name))
	if err != nil {
		m.t.Fatal(err)
	}
	return string(data)
}

// tree is every path under home with its type, mode and contents.
func (m *mac) tree() map[string]string {
	m.t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(m.Home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data := ""
		switch info.Mode().Type() {
		case 0:
			var b []byte
			b, err = os.ReadFile(path)
			data = string(b)
		case fs.ModeSymlink:
			data, err = os.Readlink(path)
		}
		tree[strings.TrimPrefix(path, m.Home)] = info.Mode().String() + " " + data
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return tree
}

func (m *mac) same(what string, want map[string]string) {
	m.t.Helper()
	have := m.tree()
	if maps.Equal(have, want) {
		return
	}
	for _, path := range slices.Sorted(maps.Keys(have)) {
		if have[path] != want[path] {
			m.t.Errorf("%s: %s is %q, was %q", what, path, have[path], want[path])
		}
	}
	for path := range want {
		if _, ok := have[path]; !ok {
			m.t.Errorf("%s: %s is gone", what, path)
		}
	}
}

var bothAgents = map[string]string{
	".claude/settings.json": richSettings,
	".codex/AGENTS.md":      "# Mine\n",
	".zshenv":               ". ~/.cargo/env",
}

func TestInstallOnAnEmptyHome(t *testing.T) {
	m := newMac(t, nil)
	out := m.install()
	var got []string
	for path, what := range m.tree() {
		got = append(got, strings.Fields(what)[0]+" "+path)
	}
	slices.Sort(got)
	want := []string{
		"-rw------- /.himem/daemon.lock", "-rw------- /.himem/installed.json", "-rw------- /.himem/path.zsh", "-rw------- /.himem/queue",
		"-rw-r--r-- /Library/LaunchAgents/dev.himem.plist", "-rwxr-xr-x /.himem/bin/himem",
		"Lrwxr-xr-x /.himem/bin/cargo", "Lrwxr-xr-x /.himem/bin/go", "Lrwxr-xr-x /.himem/bin/xcodebuild",
		"drwx------ /.himem", "drwx------ /.himem/bin", "drwx------ /.himem/run",
		"drwxr-xr-x ", "drwxr-xr-x /Library", "drwxr-xr-x /Library/LaunchAgents", "prw------- /.himem/bell",
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !m.loaded {
		t.Error("launchd does not know the job")
	}
	for _, skipped := range []string{"Skipped Claude Code", "Skipped Codex", "Skipped the zsh files"} {
		if !strings.Contains(out, skipped) {
			t.Errorf("%q not in\n%s", skipped, out)
		}
	}
	plist := m.read("Library/LaunchAgents/dev.himem.plist")
	for _, key := range []string{"RunAtLoad", "KeepAlive"} {
		if strings.Contains(plist, key) {
			t.Errorf("the plist holds %s", key)
		}
	}
}

func TestInstallTwiceChangesNothing(t *testing.T) {
	m := newMac(t, bothAgents)
	first := m.install()
	if strings.Count(first, "\n") != len(slices.Collect(strings.Lines(first))) || strings.Contains(first, "\n\n") {
		t.Errorf("not one plain line per change:\n%s", first)
	}
	tree := m.tree()
	if out := m.install(); out != "himem is already installed. Nothing changed.\n" {
		t.Errorf("second install said\n%s", out)
	}
	m.same("second install", tree)
}

func TestUninstallRestoresEveryByte(t *testing.T) {
	homes := map[string]map[string]string{
		"empty":           nil,
		"both agents":     bothAgents,
		"empty agents":    {".claude/x": "", ".codex/x": ""},
		"empty files":     {".claude/settings.json": "{}", ".codex/AGENTS.md": "", ".zshenv": "", ".zlogin": "\n"},
		"launchd folder":  {"Library/LaunchAgents/other.plist": "x"},
		"invalid setting": {".claude/settings.json": "{ // mine\n}", ".codex/AGENTS.md": "a\r\nb"},
	}
	for name, text := range settingsFiles {
		homes["settings, "+name] = map[string]string{".claude/settings.json": text}
	}
	for name, files := range homes {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, files)
			before := m.tree()
			m.install()
			m.install()
			// What a daemon leaves behind.
			for _, file := range []string{"state.json", "history.json", "runs.jsonl", "state.json.himem-12", "runs.jsonl.himem-4", "bin/himem.himem-7"} {
				m.write(m.at(file), "{}", 0o600)
			}
			if err := errorsOf(unix.Mkfifo(m.at("run/811"), 0o600), unix.Mkfifo(m.at("run/812.himem-3"), 0o600)); err != nil {
				t.Fatal(err)
			}
			m.uninstall()
			m.same("uninstall", before)
			if m.loaded {
				t.Error("launchd still knows the job")
			}
			if out := m.uninstall(); out != "himem is not installed.\n" {
				t.Errorf("a second uninstall said\n%s", out)
			}
		})
	}
}

func TestInvalidSettingsAreReported(t *testing.T) {
	m := newMac(t, map[string]string{".claude/settings.json": "{,}"})
	if out := m.install(); !strings.Contains(out, "Left ~/.claude/settings.json alone: it is not valid JSON.\n") {
		t.Errorf("install said\n%s", out)
	}
	if got := m.read(".claude/settings.json"); got != "{,}" {
		t.Errorf("settings are %q", got)
	}
}

func TestUninstallStopsWhenLaunchdDoesNotAnswer(t *testing.T) {
	m := newMac(t, bothAgents)
	m.install()
	before := m.tree()
	m.refuse = "print"
	if err := m.Uninstall(); err == nil || !strings.HasSuffix(err.Error(), "Nothing was removed") {
		t.Errorf("uninstall gave %v", err)
	}
	m.same("uninstall", before)
	if failures, _ := m.doctor(); len(failures) != 1 || !strings.Contains(failures[0], "launchd did not say") {
		t.Errorf("doctor said %q", failures)
	}
}

func TestWhatWasThereBeforeInstallStays(t *testing.T) {
	const plist = "Library/LaunchAgents/dev.himem.plist"
	for name, prepare := range map[string]func(*mac) error{
		"a copy of the plist": func(m *mac) error { return os.WriteFile(m.plistPath(), []byte(m.plist()), 0o600) },
		"a link to a copy": func(m *mac) error {
			return errorsOf(os.WriteFile(m.Home+"/job", []byte(m.plist()), 0o600), os.Symlink(m.Home+"/job", m.plistPath()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, map[string]string{"Library/LaunchAgents/x": ""})
			if err := prepare(m); err != nil {
				t.Fatal(err)
			}
			before := m.tree()
			m.install()
			if out := m.uninstall(); !strings.Contains(out, "Left ~/"+plist+" alone: ") {
				t.Errorf("uninstall said\n%s", out)
			}
			m.same("uninstall", before)
		})
	}

	t.Run("a link where himem made a folder", func(t *testing.T) {
		m := newMac(t, nil)
		m.install()
		agents := m.Home + "/Library/LaunchAgents"
		if err := errorsOf(os.Rename(agents, m.Home+"/agents"), os.Symlink("../agents", agents)); err != nil {
			t.Fatal(err)
		}
		m.uninstall()
		if target, err := os.Readlink(agents); err != nil || target != "../agents" {
			t.Errorf("the link is %q, %v", target, err)
		}
	})
	t.Run("a file made after himem's was deleted", func(t *testing.T) {
		m := newMac(t, map[string]string{".codex/x": ""})
		m.install()
		m.write(m.Home+"/.zshenv", "", 0o600)
		m.install()
		m.uninstall()
		if got := m.read(".zshenv"); got != "" {
			t.Errorf(".zshenv is %q", got)
		}
	})
}

func TestUninstallCanBeRepeatedAfterAnUnreadableFile(t *testing.T) {
	m := newMac(t, map[string]string{".codex/x": "", "custom/x": ""})
	m.ZshDir = m.Home + "/custom"
	before := m.tree()
	m.install()
	m.ZshDir = m.Home // so that only the record knows the file
	file := m.Home + "/custom/.zshenv"
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall(); err == nil || !strings.Contains(err.Error(), "himem is still installed") || !m.loaded {
		t.Errorf("uninstall gave %v", err)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	m.uninstall()
	m.same("uninstall", before)
}

func TestUninstallIsNotStoppedByAFileHimemNeverTouched(t *testing.T) {
	m := newMac(t, nil)
	m.install()
	m.write(m.CodexDir+"/AGENTS.md/x", "", 0o644)
	if out := m.uninstall(); !strings.Contains(out, "Left ~/.codex/AGENTS.md alone: ") || !strings.Contains(out, "himem is removed") {
		t.Errorf("uninstall said\n%s", out)
	}
}

func TestALostRecordIsSaid(t *testing.T) {
	for name, lose := range map[string]func(*mac) error{
		"missing": func(m *mac) error { return os.Remove(m.at(recordName)) },
		"damaged": func(m *mac) error { return os.WriteFile(m.at(recordName), []byte(`{"Folders": [`), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, bothAgents)
			m.install()
			if err := lose(m); err != nil {
				t.Fatal(err)
			}
			if out := m.uninstall(); !strings.Contains(out, "record of what himem changed is lost") {
				t.Errorf("uninstall said\n%s", out)
			}
			for name, kind := range map[string]string{".claude/settings.json": "claude", ".codex/AGENTS.md": "codex", ".zshenv": "zsh", ".zlogin": "zsh"} {
				if m.mark(kind).has(m.read(name)) {
					t.Errorf("%s is %q", name, m.read(name))
				}
			}
			if out := m.install(); strings.Contains(out, "lost") {
				t.Errorf("a new install said\n%s", out)
			}
		})
	}
}

func TestLinkedFilesAreEditedThroughTheLink(t *testing.T) {
	m := newMac(t, map[string]string{
		"dotfiles/settings.json": richSettings, "dotfiles/zshenv": "export A=1\n", "dotfiles/agents.md": "# Mine\n",
		".claude/x": "", ".codex/x": "",
	})
	target := filepath.Join(m.Home, "dotfiles/settings.json")
	if err := errorsOf(
		os.Symlink("../dotfiles/settings.json", m.Home+"/.claude/settings.json"),
		os.Symlink(m.Home+"/dotfiles/zshenv", m.Home+"/.zshenv"),
		os.Symlink("../dotfiles/agents.md", m.Home+"/.codex/AGENTS.md"),
		os.Chmod(target, 0o640),
		unix.Setxattr(target, "user.mine", []byte("kept"), 0),
	); err != nil {
		t.Fatal(err)
	}
	before := m.tree()
	m.install()
	after := m.tree()
	for _, link := range []string{"/.claude/settings.json", "/.zshenv", "/.codex/AGENTS.md"} {
		if after[link] != before[link] {
			t.Errorf("%s was replaced by %s", link, after[link])
		}
	}
	for _, file := range []string{"dotfiles/settings.json", "dotfiles/zshenv", "dotfiles/agents.md"} {
		if !strings.Contains(m.read(file), "himem") {
			t.Errorf("%s was not edited", file)
		}
	}
	value := make([]byte, 16)
	if n, err := unix.Getxattr(target, "user.mine", value); err != nil || string(value[:n]) != "kept" {
		t.Errorf("the extended attribute is %q, %v", value[:max(n, 0)], err)
	}
	m.uninstall()
	m.same("uninstall", before)
}

func TestUpgradeKeepsWhatADaemonHolds(t *testing.T) {
	m := newMac(t, bothAgents)
	m.install()
	inode := func(name string) uint64 {
		var st unix.Stat_t
		if err := unix.Stat(m.at(name), &st); err != nil {
			t.Fatal(err)
		}
		return st.Ino
	}
	held := []string{"queue", "bell", "daemon.lock"}
	var before []uint64
	for _, name := range held {
		before = append(before, inode(name))
	}
	binary := inode("bin/himem")

	m.write(m.Binary, "himem, second version", 0o755)
	if err := os.Remove(filepath.Join(filepath.Dir(m.Binary), "../tools/cargo")); err != nil {
		t.Fatal(err)
	}
	out := m.install()
	for i, name := range held {
		if inode(name) != before[i] {
			t.Errorf("%s was replaced", name)
		}
	}
	if got := m.read(".himem/bin/himem"); got != "himem, second version" || inode("bin/himem") == binary {
		t.Errorf("binary is %q, and must be a new file", got)
	}
	if want := "Updated ~/.himem/bin/himem\nRemoved shims for tools that are not on PATH: cargo\n"; !strings.HasPrefix(out, want) {
		t.Errorf("upgrade said\n%s", out)
	}
}

// age turns an installation into one that an earlier himem made. If interrupted, today's himem
// then saved its record of an upgrade and did nothing else.
func (m *mac) age(interrupted bool) {
	m.t.Helper()
	old := strings.NewReplacer(`"timeout": 5`, `"timeout": 3`, "Several coding agents", "Many agents",
		"fi # himem", "fi # by himem", "Interactive", "Standard").Replace
	rec, _, err := m.loadRecord()
	if err != nil {
		m.t.Fatal(err)
	}
	for _, file := range rec.Files {
		data, err := os.ReadFile(file.Path)
		if err != nil || old(string(data)) == string(data) {
			m.t.Fatalf("%s holds no older text, %v", file.Path, err)
		}
		m.write(file.Path, old(string(data)), 0o644)
		for i, piece := range file.Versions[0] {
			file.Versions[0][i] = old(piece)
		}
	}
	m.write(m.at(recordName), rec.encode(), 0o600)
	if !interrupted {
		return
	}
	in := installer{Config: m.Config, rec: rec, saved: content{exists: true, text: rec.encode()}}
	for _, file := range slices.Clone(rec.Files) {
		edit, err := in.Config.plan(rec, file.Path, file.Kind)
		if err != nil || edit == nil {
			m.t.Fatalf("no upgrade for %s, %v", file.Path, err)
		}
		in.rec.set(edit.file)
	}
	if err := in.save(); err != nil {
		m.t.Fatal(err)
	}
}

func TestAnOlderHimemIsReplacedAndRemoved(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		t.Run(fmt.Sprintf("interrupted %t", interrupted), func(t *testing.T) {
			m := newMac(t, bothAgents)
			before := m.tree()
			m.install()
			today := m.tree()
			m.age(interrupted)
			m.uninstall()
			m.same("uninstall", before)

			m.install()
			m.age(interrupted)
			out := m.install()
			for _, name := range []string{".claude/settings.json", ".codex/AGENTS.md", ".zshenv", "Library/LaunchAgents/dev.himem.plist"} {
				if m.tree()["/"+name] != today["/"+name] {
					t.Errorf("%s is %q after\n%s", name, m.read(name), out)
				}
			}
			m.uninstall()
			m.same("upgrade and uninstall", before)
		})
	}
}

func TestAFailedStepUndoesTheRun(t *testing.T) {
	folder := func(name string) func(*mac) {
		return func(m *mac) { m.write(filepath.Join(m.Home, name, "x"), "", 0o644) }
	}
	for name, breakIt := range map[string]func(*mac){
		"bell is a file":        func(m *mac) { m.write(m.at("bell"), "", 0o644) },
		"no binary":             func(m *mac) { m.Binary += "-missing" },
		"a shim is a real file": func(m *mac) { m.write(m.at("bin", "xcodebuild"), "", 0o755) },
		"LaunchAgents":          func(m *mac) { m.write(m.Home+"/Library/LaunchAgents", "", 0o644) },
		"bootstrap":             func(m *mac) { m.refuse = "bootstrap" },
		"AGENTS.md":             folder(".codex/AGENTS.md"),
		".zshenv":               folder(".zshenv"),
		".zlogin, the last":     folder(".zlogin"),
	} {
		t.Run("first install, "+name, func(t *testing.T) {
			m := newMac(t, map[string]string{".claude/x": "", ".codex/x": ""})
			breakIt(m)
			before := m.tree()
			err := m.Install()
			if err == nil || !strings.HasSuffix(err.Error(), "Every change this run made was undone") {
				t.Fatalf("install gave %v\n%s", err, &m.out)
			}
			m.same("failed install", before)
			if m.loaded {
				t.Error("launchd still knows the job")
			}
		})
	}

	t.Run("damaged installation", func(t *testing.T) {
		m := newMac(t, nil)
		m.install()
		if err := os.Remove(m.at("bell")); err != nil {
			t.Fatal(err)
		}
		m.write(m.at("bell"), "", 0o600)
		before := m.tree()
		if err := m.Install(); err == nil || !strings.HasSuffix(err.Error(), "Every change this run made was undone") {
			t.Errorf("install gave %v", err)
		}
		m.same("failed repair", before)
	})

	t.Run("upgrade", func(t *testing.T) {
		m := newMac(t, map[string]string{".claude/x": "", ".codex/x": ""})
		m.install()
		if err := os.Remove(m.Home + "/.zlogin"); err != nil {
			t.Fatal(err)
		}
		folder(".zlogin")(m)
		old := strings.Replace(m.plist(), "Interactive", "Standard", 1)
		m.write(m.plistPath(), old, 0o644)
		rec, _, _ := m.loadRecord()
		rec.file(m.plistPath()).Versions = []version{{old}}
		m.write(m.at("installed.json"), rec.encode(), 0o600)
		m.write(m.Binary, "himem, second version", 0o755)
		m.write(m.at("path.zsh"), "# old\n", 0o600)
		before := m.tree()
		if err := m.Install(); err == nil {
			t.Fatal("install worked")
		}
		m.same("failed upgrade", before)
		if !m.loaded {
			t.Error("the job was not put back")
		}
	})
}

// onSay runs f once, when himem has said a line that holds text.
type onSay struct {
	text string
	f    func()
}

func (o *onSay) Write(b []byte) (int, error) {
	if f := o.f; f != nil && strings.Contains(string(b), o.text) {
		o.f = nil
		f()
	}
	return len(b), nil
}

func TestAFailedStepKeepsWhatAPersonSavedMeanwhile(t *testing.T) {
	const theirs = `{"model": "opus"}`
	for name, files := range map[string]map[string]string{
		"new file": {".claude/x": ""}, "old file": {".claude/settings.json": "{}"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t, files)
			m.write(m.CodexDir+"/AGENTS.md/x", "", 0o644) // the step after the settings fails
			settings := m.ClaudeDir + "/settings.json"
			m.write(m.Home+"/theirs", theirs, 0o600)
			m.Out = &onSay{"~/.claude/settings.json", func() { _ = os.Rename(m.Home+"/theirs", settings) }}
			before := m.tree()
			delete(before, "/theirs")
			before["/.claude/settings.json"] = "-rw------- " + theirs

			err := m.Install()
			if err == nil || !strings.Contains(err.Error(), settings+" changed while himem was working") || strings.Contains(err.Error(), "Every change") {
				t.Errorf("install gave %v", err)
			}
			if !m.installed() {
				t.Error("the record is gone")
			}
			m.Out = &m.out
			m.uninstall()
			m.same("failed install and uninstall", before)
		})
	}
}

func TestOneRunAtATime(t *testing.T) {
	m := newMac(t, bothAgents)
	before := m.tree()
	other := m.Config
	for name, run := range map[string]func() error{"install": other.Install, "uninstall": other.Uninstall} {
		var err error
		m.Out = &onSay{"Created ~/.himem", func() { err = run() }}
		m.install()
		if err == nil || !strings.Contains(err.Error(), "another himem install or uninstall is running") {
			t.Errorf("a second %s gave %v", name, err)
		}
		m.uninstall()
		m.same(name, before)
	}
}

func TestEditedEntriesStay(t *testing.T) {
	m := newMac(t, bothAgents)
	m.install()
	edit := func(name, old, new string) {
		text := m.read(name)
		if !strings.Contains(text, old) {
			t.Fatalf("%q not in %s", old, name)
		}
		m.write(filepath.Join(m.Home, name), strings.Replace(text, old, new, 1), 0o644)
	}
	edit(".zshenv", "if [[ -r ~/.himem", "# if [[ -r ~/.himem")
	edit(".codex/AGENTS.md", "Several coding agents", "Many agents")
	edit(".claude/settings.json", `"timeout": 5`, `"timeout": 60`)
	edit("Library/LaunchAgents/dev.himem.plist", "<integer>1<", "<integer>9<")
	tree := m.tree()
	m.install()
	m.same("install over edits", tree)

	out := m.uninstall()
	for name, text := range map[string]string{
		".zshenv": "# if [[ -r ~/.himem", ".codex/AGENTS.md": "Many agents",
		".claude/settings.json": `"timeout": 60`, "Library/LaunchAgents/dev.himem.plist": "<integer>9<",
	} {
		if !strings.Contains(m.read(name), text) {
			t.Errorf("%s lost %q", name, text)
		}
		if !strings.Contains(out, "~/"+name) {
			t.Errorf("uninstall did not mention %s:\n%s", name, out)
		}
	}
	if strings.Contains(m.read(".claude/settings.json"), "subagent-start") {
		t.Error("the entry that was not edited is still there")
	}
}

func TestUninstallKeepsAStrangersFile(t *testing.T) {
	m := newMac(t, nil)
	m.install()
	names := []string{
		"bin/himem.old", "bin/mine", "history.json.bak", "installed.json.himem-1x", "path.zsh.orig", "queue-notes", "run/12", "run/notes.txt",
	}
	for _, name := range names {
		m.write(m.at(name), "keep", 0o755)
	}
	if err := os.Symlink("../bin/mine", m.at("bin/tool")); err != nil {
		t.Fatal(err)
	}
	want := "Left ~/.himem: it holds bin/himem.old, bin/mine, bin/tool, " + strings.Join(names[2:], ", ") + ", which himem did not make."
	if out := m.uninstall(); !strings.Contains(out, want) {
		t.Errorf("uninstall said\n%s", out)
	}
	for _, name := range names {
		if m.read(filepath.Join(".himem", name)) != "keep" {
			t.Errorf("%s changed", name)
		}
	}
	if out := m.uninstall(); !strings.HasSuffix(out, "himem is not installed.\n") {
		t.Errorf("a second uninstall said\n%s", out)
	}
}

func TestLinkedFoldersAreNotFollowed(t *testing.T) {
	for link, files := range map[string]map[string]string{
		".himem":     {"mine/run/notes": "mine", "mine/queue": "mine", "mine/bin/himem": "mine"},
		".himem/bin": {"mine/himem": "mine", ".himem/run/811": "mine"},
		".himem/run": {"mine/811": "mine", ".himem/notes": "mine"},
	} {
		t.Run(link, func(t *testing.T) {
			m := newMac(t, files)
			if err := os.Symlink(m.Home+"/mine", filepath.Join(m.Home, link)); err != nil {
				t.Fatal(err)
			}
			before := m.tree()
			if err := m.Install(); err == nil || !strings.Contains(err.Error(), "Move it away") {
				t.Errorf("install gave %v", err)
			}
			m.same("install", before)
			if err := m.Uninstall(); err == nil || !strings.Contains(err.Error(), "Move it away") {
				t.Errorf("uninstall gave %v", err)
			}
			m.same("uninstall", before)
			if failures, _ := m.doctor(); len(failures) == 0 || !strings.Contains(failures[len(failures)-1], "~/"+link+" is not what himem made. Move it away") {
				t.Errorf("doctor said %q", failures)
			}
		})
	}
}

func TestAnotherHomesRecordIsNotRead(t *testing.T) {
	other, m := newMac(t, map[string]string{".claude/x": ""}), newMac(t, nil)
	other.install()
	before := other.tree()
	if err := os.Symlink(other.at(), m.at()); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(m.Install(), m.Uninstall(), m.Doctor()); strings.Count(fmt.Sprint(err), "\n") != 2 {
		t.Errorf("not every run failed: %v", err)
	}
	other.same("a link to it", before)
	if !other.loaded {
		t.Error("the other job was stopped")
	}
}

func TestSeparateZshFolder(t *testing.T) {
	m := newMac(t, map[string]string{".codex/x": "", ".zshenv": "export ZDOTDIR=~/.config/zsh\n", ".config/zsh/.zshrc": ""})
	m.ZshDir = filepath.Join(m.Home, ".config/zsh")
	before := m.tree()
	m.install()
	for _, name := range []string{".zshenv", ".config/zsh/.zshenv", ".config/zsh/.zlogin"} {
		if !strings.Contains(m.read(name), zshLine) {
			t.Errorf("%s lacks the line", name)
		}
	}
	m.ZshDir = m.Home // uninstall from a shell without ZDOTDIR
	m.uninstall()
	m.same("uninstall", before)
}
