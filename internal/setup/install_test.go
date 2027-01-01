package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/words"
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

// A daemon and its callers meet at these files, so a daemon that holds an old one must end.
func TestANewBellRestartsTheDaemon(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"bell", "queue", "daemon.lock"} {
		m := newMac(t, nil)
		m.install()
		stopped := false
		m.onBootout = func() { stopped = true }
		if m.install(); stopped {
			t.Error("an install that changes nothing stopped the daemon")
		}
		if err := os.Remove(m.at(name)); err != nil {
			t.Fatal(err)
		}
		if stop := m.stopped(1, func() error { return m.Install() }); stop.line != "Created ~/.himem/"+name {
			t.Fatalf("stopped after %q", stop.line)
		}
		if m.install(); !stopped || !m.loaded {
			t.Errorf("a new %s, in an install that stopped and one that went on: daemon stopped %v, job loaded %v", name, stopped, m.loaded)
		}
	}
}

func TestTheRecordDoesNotGoThroughALink(t *testing.T) {
	t.Parallel()
	m := newMac(t, map[string]string{"notes": "mine\n"})
	m.install()
	if err := errorsOf(os.Remove(m.at(recordName)), os.Symlink("../notes", m.at(recordName))); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(); err == nil || !strings.Contains(err.Error(), "Move it away") {
		t.Errorf("install said %v", err)
	}
	if err := m.Uninstall(); err == nil || !strings.Contains(err.Error(), "Move it away") {
		t.Errorf("uninstall said %v", err)
	}
	if got := m.read("notes"); got != "mine\n" {
		t.Errorf("the file behind the link holds %q", got)
	}
}

func TestInstallClosesTheRecordToOthers(t *testing.T) {
	t.Parallel()
	m := newMac(t, nil)
	m.install()
	if err := os.Chmod(m.at(recordName), 0o644); err != nil {
		t.Fatal(err)
	}
	m.install()
	if info, err := os.Stat(m.at(recordName)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
}

func TestInstallOnAnEmptyHome(t *testing.T) {
	t.Parallel()
	m := newMac(t, nil)
	out := m.install()
	var got []string
	for path, what := range m.tree() {
		got = append(got, strings.Fields(what)[0]+" "+path)
	}
	slices.Sort(got)
	want := []string{
		"-rw------- /.himem/daemon.lock", "-rw------- /.himem/installed.json", "-rw------- /.himem/path", "-rw------- /.himem/path.zsh", "-rw------- /.himem/queue",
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
	for _, skipped := range []string{"Skipped ~/.claude/settings.json", "Skipped ~/.codex/AGENTS.md", "Skipped the zsh files"} {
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
	t.Parallel()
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
	t.Parallel()
	homes := map[string]map[string]string{
		"empty":           nil,
		"both agents":     bothAgents,
		"empty agents":    {".claude/x": "", ".codex/x": ""},
		"empty files":     {".claude/settings.json": "{}", ".codex/AGENTS.md": "", ".zshenv": "", ".zlogin": "\n"},
		"launchd folder":  {"Library/LaunchAgents/other.plist": "x"},
		"invalid setting": {".claude/settings.json": "{ // mine\n}", ".codex/AGENTS.md": "a\r\nb"},
		"open commands":   {".codex/x": "", ".zshenv": "a &&\n", ".zlogin": "cat <<EOF\n"},
	}
	for name, text := range settingsFiles {
		homes["settings, "+name] = map[string]string{".claude/settings.json": text}
	}
	for name, files := range homes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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

func TestUninstallStopsWhenLaunchdDoesNotAnswer(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	for name, prepare := range map[string]func(*mac) error{
		"a copy of the plist": func(m *mac) error { return os.WriteFile(m.plistPath(), []byte(m.plist()), 0o600) },
		"a link to a copy": func(m *mac) error {
			return errorsOf(os.WriteFile(m.Home+"/job", []byte(m.plist()), 0o600), os.Symlink(m.Home+"/job", m.plistPath()))
		},
		"himem's own text": func(m *mac) error {
			m.write(m.CodexDir+"/AGENTS.md", "An example:\n```md\n"+codexText+"\n```\n", 0o644)
			m.write(m.Home+"/.zshenv", zshLine+"\n", 0o644)
			return nil
		},
		"text that is not UTF-8": func(m *mac) error {
			m.write(m.CodexDir+"/AGENTS.md", "caf\xe9\n", 0o644)
			m.write(m.Home+"/.zshenv", "export A=\xff", 0o644)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, map[string]string{"Library/LaunchAgents/x": ""})
			if err := prepare(m); err != nil {
				t.Fatal(err)
			}
			before := m.tree()
			m.install()
			m.uninstall()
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
	t.Parallel()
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
	t.Parallel()
	m := newMac(t, nil)
	m.install()
	m.write(m.CodexDir+"/AGENTS.md/x", "", 0o644)
	if out := m.uninstall(); !strings.Contains(out, "himem is removed") {
		t.Errorf("uninstall said\n%s", out)
	}
}

func TestWithoutARecordAPersonsFilesStay(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(*mac) error{
		"missing": func(m *mac) error { return os.Remove(m.at(recordName)) },
		"cut off": func(m *mac) error { return os.Truncate(m.at(recordName), 40) },
		"empty":   func(m *mac) error { return os.WriteFile(m.at(recordName), []byte("{}"), 0o600) },
		"changed": func(m *mac) error {
			text := strings.Replace(m.read(".himem/installed.json"), `"Existed": true`, `"Existed": false`, 1)
			return os.WriteFile(m.at(recordName), []byte(text), 0o600)
		},
		"without a job": func(m *mac) error {
			return os.WriteFile(m.at(recordName), []byte(record{Version: recordVersion}.encode()), 0o600)
		},
	} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, install again %t", name, again), func(t *testing.T) {
				t.Parallel()
				m := newMac(t, bothAgents)
				m.install()
				if err := lose(m); err != nil {
					t.Fatal(err)
				}
				if again {
					if out := m.install(); !strings.Contains(out, "Started a new ~/.himem/installed.json") {
						t.Errorf("install said\n%s", out)
					}
				}
				want := m.tree()
				maps.DeleteFunc(want, func(path, _ string) bool { return strings.HasPrefix(path, "/.himem") })
				out := m.uninstall()
				m.same("uninstall", want)
				if m.loaded || !again && !strings.Contains(out, "himem has no record of what it changed") {
					t.Errorf("job loaded %t, uninstall said\n%s", m.loaded, out)
				}
				for _, line := range []string{
					"~/.zshenv. If you do not want that, delete the line in it that sources ~/.himem/path.zsh.",
					"~/.zlogin. If you do not want that, delete the line in it",
					"~/.codex/AGENTS.md. If you do not want that, delete the block in it from <!-- himem:begin --> to <!-- himem:end -->.",
					"~/.claude/settings.json. If you do not want that, delete the hooks in it that run ~/.himem/bin/himem.",
					"~/Library/LaunchAgents/dev.himem.plist. If you do not want that, delete that file.",
				} {
					if !strings.Contains(out, "himem is still in "+line) {
						t.Errorf("uninstall did not say %q:\n%s", line, out)
					}
				}
			})
		}
	}
}

func TestUninstallNamesEveryEntryItLeaves(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(*mac)
		names  []string
	}{
		"in the file that Codex reads first": {func(m *mac) {
			m.write(m.CodexDir+"/AGENTS.override.md", "# Mine\n"+codexText+"\n", 0o644)
		}, []string{".codex/AGENTS.override.md"}},
		"in that file, where CODEX_HOME pointed before": {func(m *mac) {
			m.uninstall()
			m.CodexDir = m.Home + "/other"
			m.write(m.CodexDir+"/AGENTS.override.md", codexText+"\n", 0o644)
			m.install()
			m.CodexDir = m.Home + "/.codex"
		}, []string{"other/AGENTS.override.md"}},
		"in the usual folders, after the record is lost and the variables are set": {func(m *mac) {
			_ = os.Remove(m.at(recordName))
			m.write(m.Home+"/other/x", "", 0o644)
			m.CodexDir, m.ClaudeDir, m.ZshDir = m.Home+"/other", m.Home+"/other", m.Home+"/other"
		}, []string{".codex/AGENTS.md", ".claude/settings.json", ".zshenv", ".zlogin"}},
		"in a plist that `defaults` made binary": {func(m *mac) {
			out, err := exec.Command("/usr/bin/defaults", "write", strings.TrimSuffix(m.plistPath(), ".plist"), "ThrottleInterval", "-int", "5").CombinedOutput()
			if err != nil || !strings.HasPrefix(m.read("Library/LaunchAgents/dev.himem.plist"), "bplist") {
				m.t.Fatalf("defaults: %v %s", err, out)
			}
		}, []string{"Library/LaunchAgents/dev.himem.plist"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, bothAgents)
			m.install()
			test.change(m)
			out := m.uninstall()
			for _, name := range test.names {
				if !strings.Contains(out, "himem is still in ~/"+name+". ") {
					t.Errorf("uninstall did not name %s:\n%s", name, out)
				}
			}
			if m.loaded {
				t.Error("the job is still loaded")
			}
		})
	}
}

func TestStrayCopiesAreNamedAndStay(t *testing.T) {
	t.Parallel()
	const link = "dotfiles/zshenv"
	m := newMac(t, map[string]string{
		link: "export A=1\n", ".codex/AGENTS.md": "# Mine\n",
		link + ".himem-12": "half", ".zshenv.himem-20261229": "mine", ".codex/AGENTS.md.himem-4294967295": "half",
		".zshenv.himem-mine": "mine", ".zshenv.himem-12.bak": "mine", ".zshenv.himem-20261229093015": "mine", ".bashrc.himem-12": "mine",
	})
	if err := os.Symlink(m.Home+"/"+link, m.Home+"/.zshenv"); err != nil {
		t.Fatal(err)
	}
	before := m.tree()
	if out := m.uninstall(); out != "himem is not installed.\n" {
		t.Errorf("uninstall without himem said\n%s", out)
	}
	for name, run := range map[string]func() string{"install": m.install, "uninstall": m.uninstall} {
		if name == "uninstall" {
			m.install()
		}
		out := run()
		for _, name := range []string{link + ".himem-12", ".zshenv.himem-20261229", ".codex/AGENTS.md.himem-4294967295"} {
			if !strings.Contains(out, "~/"+name+" looks like a copy of ") {
				t.Errorf("%s was not named:\n%s", name, out)
			}
		}
		if n := strings.Count(out, "looks like a copy"); n != 3 {
			t.Errorf("%d copies were named:\n%s", n, out)
		}
		if !strings.Contains(out, "your last edit") || words.Denial.MatchString(out) {
			t.Errorf("unexpected advice about a copy:\n%s", out)
		}
	}
	m.uninstall()
	m.same("both", before)
}

func TestANewerRecordStopsEverything(t *testing.T) {
	t.Parallel()
	m := newMac(t, bothAgents)
	m.install()
	rec, _ := m.loadRecord()
	rec.Version++
	m.write(m.at(recordName), rec.encode(), 0o600)
	m.write(m.Binary, "himem, an older version", 0o755)
	before := m.tree()
	for name, run := range map[string]func() error{"install": m.Install, "uninstall": m.Uninstall, "doctor": m.Doctor} {
		m.out.Reset()
		if err := run(); err == nil || !strings.Contains(m.out.String()+err.Error(), "a newer himem wrote") {
			t.Errorf("%s gave %v", name, err)
		}
		m.same(name, before)
	}
}

func TestLinkedFilesAreEditedThroughTheLink(t *testing.T) {
	t.Parallel()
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
		exec.Command("/bin/chmod", "+a", "everyone allow read", target).Run(),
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
	if out, err := exec.Command("/bin/ls", "-le", target).Output(); err != nil || !strings.Contains(string(out), "everyone allow read") {
		t.Errorf("the access list is gone: %s, %v", out, err)
	}
	m.uninstall()
	m.same("uninstall", before)
}

func TestUpgradeKeepsWhatADaemonHolds(t *testing.T) {
	t.Parallel()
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

// age turns an installation into one that an earlier himem made, as older changes its texts.
func (m *mac) age(older func(string) string) {
	m.t.Helper()
	rec, err := m.loadRecord()
	if err != nil || rec == nil {
		m.t.Fatalf("no record, %v", err)
	}
	for i, e := range rec.Files {
		text := string(e.Before) + older(string(e.After[len(e.Before):]))
		if e.Kind == "claude" {
			text = older(string(e.After))
		}
		if now, _ := read(e.Path); now.text != string(e.After) || text == now.text {
			m.t.Fatalf("%s holds no older text", e.Path)
		}
		rec.Files[i].After = []byte(text)
		if err := os.WriteFile(e.Path, []byte(text), 0); err != nil {
			m.t.Fatal(err)
		}
	}
	m.write(m.at(recordName), rec.encode(), 0o600)
}

var older = strings.NewReplacer(`"timeout": 5`, `"timeout": 3`, " hook claude ", " claude-hook ", "Several coding agents", "Many agents",
	"fi # himem", "fi # by himem", "Interactive", "Standard").Replace

func TestAnOlderHimemIsReplacedAndRemoved(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(string) string{
		"as it was": func(text string) string { return text },
		"changed around it": func(text string) string {
			if strings.HasPrefix(text, "{") {
				return strings.Replace(text, "{", "{\"mine\": 1,", 1)
			}
			return "export MINE=1\n" + text
		},
		"with other line ends": func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := []string{".claude/settings.json", ".codex/AGENTS.md", ".zshenv"}
			var after, want [2]map[string]string
			for i, upgrade := range []bool{false, true} {
				m := newMac(t, bothAgents)
				m.write(m.Home+"/.zshenv", ". ~/.cargo/env\n", 0o644)
				original := map[string]string{}
				for _, name := range files {
					original[name] = edit(m.read(name))
				}
				m.install()
				m.age(older)
				for _, name := range files {
					m.write(filepath.Join(m.Home, name), edit(m.read(name)), 0o644)
				}
				if upgrade {
					if out := m.install(); strings.Count(out, "Updated himem in ") != 5 {
						t.Errorf("install said\n%s", out)
					}
					if failures, _ := m.doctor(); len(failures) > 0 {
						t.Errorf("doctor said %q", failures)
					}
					for _, name := range files {
						if text := m.read(name); older(text) == text || strings.Contains(text, "claude-hook") || strings.Contains(text, "Many agents") {
							t.Errorf("%s is %q", name, text)
						}
					}
				}
				if out := m.uninstall(); strings.Contains(out, "still in") {
					t.Errorf("uninstall said\n%s", out)
				}
				after[i], want[i] = map[string]string{}, original
				for _, name := range files {
					after[i][name] = m.read(name)
				}
				if exists(m.plistPath()) || exists(m.Home+"/.zlogin") {
					t.Error("a file that himem made is left")
				}
			}
			for i := range after {
				for name, text := range after[i] {
					if text != want[i][name] {
						t.Errorf("run %d: %s is %q, want %q", i, name, text, want[i][name])
					}
				}
			}
		})
	}
}

// Every line that himem says marks a finished change, so the writer can stop a run at each of
// them, as a crash would.
type stopAt struct {
	n    int
	line string
}

func (s *stopAt) Write(b []byte) (int, error) {
	if s.n--; s.n == 0 {
		s.line = strings.TrimSpace(string(b))
		panic(s)
	}
	return len(b), nil
}

func (m *mac) stopped(n int, run func() error) (stop *stopAt) {
	stop = &stopAt{n: n}
	m.Out = stop
	defer func() {
		m.Out = &m.out
		if v := recover(); v != nil && v != stop {
			panic(v)
		}
	}()
	if err := run(); err != nil {
		m.t.Error(err)
	}
	return stop
}

func TestARunThatStopsCanBeContinuedOrRemoved(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"install", "upgrade", "uninstall"} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, install again %t", kind, again), func(t *testing.T) {
				t.Parallel()
				for n := 1; ; n++ {
					m := newMac(t, bothAgents)
					before := m.tree()
					run := m.Config.Install
					if kind != "install" {
						m.install()
					}
					if kind == "upgrade" {
						m.age(older)
						m.write(m.Binary, "himem, second version", 0o755)
					}
					stop := m.stopped(n, func() error {
						if kind == "uninstall" {
							return m.Uninstall()
						}
						run = m.Install
						return run()
					})
					if stop.n > 0 {
						if n < 6 {
							t.Errorf("only %d places to stop", n-1)
						}
						return
					}
					if again {
						m.install()
						if failures, _ := m.doctor(); len(failures) > 0 {
							t.Errorf("stopped after %q, installed again, and doctor said %q", stop.line, failures)
						}
					}
					if out := m.uninstall(); strings.Contains(out, "still in") {
						t.Errorf("uninstall said\n%s", out)
					}
					m.same("stopped after "+stop.line, before)
				}
			})
		}
	}
}

// The moments between the three writes of an upgrade say nothing, so each is made by hand.
func TestAStopInsideOneEdit(t *testing.T) {
	t.Parallel()
	for _, moment := range []string{"the old entry is out", "the record is new"} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, install again %t", moment, again), func(t *testing.T) {
				t.Parallel()
				m := newMac(t, bothAgents)
				before := m.tree()
				m.install()
				m.age(older)
				rec, err := m.loadRecord()
				if err != nil {
					t.Fatal(err)
				}
				in := installer{Config: m.Config, rec: rec}
				for _, e := range slices.Clone(rec.Files) {
					change, err := m.plan(rec, target{e.Path, e.Kind})
					if err != nil || change == nil {
						t.Fatalf("no upgrade for %s, %v", e.Path, err)
					}
					if err := swap(e.Path, change.now, change.without, 0); err != nil {
						t.Fatal(err)
					}
					if moment == "the record is new" {
						rec.set(change.entry, nil)
						if err := in.save(); err != nil {
							t.Fatal(err)
						}
					}
				}
				if again {
					m.install()
				}
				m.uninstall()
				m.same("uninstall", before)
			})
		}
	}
}

func TestAFailedStepSaysWhatIsInPlace(t *testing.T) {
	t.Parallel()
	folder := func(name string) func(*mac) {
		return func(m *mac) { m.write(filepath.Join(m.Home, name, "x"), "", 0o644) }
	}
	for name, test := range map[string]struct {
		harm func(*mac)
		cure func(*mac) error
		done string
	}{
		"bell is a file": {func(m *mac) { m.write(m.at("bell"), "", 0o644) }, func(m *mac) error { return os.Remove(m.at("bell")) }, "nothing."},
		"no binary":      {func(m *mac) { m.Binary += "x" }, func(m *mac) error { m.Binary = strings.TrimSuffix(m.Binary, "x"); return nil }, "nothing."},
		"a file for a shim": {func(m *mac) { m.write(m.at("bin", "xcodebuild"), "", 0o755) },
			func(m *mac) error { return os.Remove(m.at("bin", "xcodebuild")) }, "~/.himem."},
		"LaunchAgents is a file": {func(m *mac) { m.write(m.Home+"/Library/LaunchAgents", "", 0o644) },
			func(m *mac) error { return os.Remove(m.Home + "/Library/LaunchAgents") }, "~/.himem, the shims."},
		"bootstrap": {func(m *mac) { m.refuse = "bootstrap" }, func(m *mac) error { m.refuse = ""; return nil }, "~/.himem, the shims."},
		".zlogin":   {folder(".zlogin"), func(m *mac) error { return os.RemoveAll(m.Home + "/.zlogin") }, "the launchd job, ~/.zshenv."},
		"AGENTS.md": {folder(".codex/AGENTS.md"), func(m *mac) error { return os.RemoveAll(m.CodexDir + "/AGENTS.md") }, "~/.zshenv, ~/.zlogin."},
		"settings.json": {folder(".claude/settings.json"), func(m *mac) error { return os.RemoveAll(m.ClaudeDir + "/settings.json") },
			"~/.zlogin, ~/.codex/AGENTS.md."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, map[string]string{".claude/x": "", ".codex/x": "", "Library/x": ""})
			clean := m.tree()
			test.harm(m)
			before := m.tree()
			for range 2 {
				err := m.Install()
				if err == nil || !strings.Contains(err.Error(), "Done before that: ") || !strings.Contains(err.Error(), test.done+" `himem install` continues") {
					t.Fatalf("install gave %v", err)
				}
			}
			if name != "bell is a file" && name != "a file for a shim" { // both keep ~/.himem there
				m.uninstall()
				m.same("failed install and uninstall", before)
				if m.loaded {
					t.Error("launchd still knows the job")
				}
				_ = m.Install()
			}
			if err := test.cure(m); err != nil {
				t.Fatal(err)
			}
			m.install()
			if failures, _ := m.doctor(); len(failures) > 0 {
				t.Errorf("doctor said %q", failures)
			}
			m.uninstall()
			m.same("continued install and uninstall", clean)
		})
	}
}

func TestInstallNamesCompletedStepsWithoutADenial(t *testing.T) {
	t.Parallel()
	m := newMac(t, map[string]string{"sandbox/AGENTS.md": "# Mine\n", ".claude/settings.json/x": ""})
	m.CodexDir = m.Home + "/sandbox"
	err := m.Install()
	if err == nil || !strings.Contains(err.Error(), "Install stopped at ~/.claude/settings.json") {
		t.Fatalf("install gave %v", err)
	}
	for _, text := range []string{err.Error(), m.out.String()} {
		if words.Denial.MatchString(text) || !strings.Contains(text, m.short(m.codexFile().path)) {
			t.Errorf("unexpected path in %q", text)
		}
	}
}

func TestAForeignJobStopsInstall(t *testing.T) {
	t.Parallel()
	const plist = "/Library/LaunchAgents/dev.himem.plist"
	for name, harm := range map[string]func(*mac){
		"file":          func(m *mac) { m.write(m.plistPath(), "<plist>mine</plist>", 0o644) },
		"file, loaded":  func(m *mac) { m.write(m.plistPath(), "<plist>mine</plist>", 0o644); m.loaded = true },
		"only launchd":  func(m *mac) { m.loaded = true },
		"after himem's": func(m *mac) { m.install(); m.write(m.plistPath(), "<plist>mine</plist>", 0o644) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMac(t, map[string]string{"Library/LaunchAgents/x": "", ".codex/AGENTS.md": "# Mine\n"})
			harm(m)
			loaded, before := m.loaded, m.tree()[plist]
			err := m.Install()
			if err == nil || !strings.Contains(err.Error(), "launchctl bootout gui/") || !strings.Contains(err.Error(), "~"+plist+" away") {
				t.Errorf("install gave %v", err)
			}
			m.uninstall()
			if m.loaded != loaded || m.tree()[plist] != before || m.read(".codex/AGENTS.md") != "# Mine\n" {
				t.Errorf("loaded %t, plist %q", m.loaded, m.tree()[plist])
			}
			// What the message says to do.
			_ = os.Remove(m.plistPath())
			m.loaded = false
			m.install()
		})
	}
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

func TestAFileThatIsSavedDuringARunStays(t *testing.T) {
	t.Parallel()
	const theirs = `{"model": "opus"}`
	m := newMac(t, map[string]string{".claude/settings.json": "{}"})
	settings := m.ClaudeDir + "/settings.json"
	change, err := m.plan(nil, m.claudeFile())
	if err != nil {
		t.Fatal(err)
	}
	m.write(settings, theirs, 0o644)
	in := installer{Config: m.Config, rec: &record{Version: recordVersion}}
	m.write(m.at("x"), "", 0o600)
	if err := in.apply(change); err == nil || !strings.Contains(err.Error(), shownPath(settings)+" changed while himem was working") {
		t.Errorf("apply gave %v", err)
	}
	if got := m.read(".claude/settings.json"); got != theirs {
		t.Errorf("settings are %q", got)
	}
}

func TestOneRunAtATime(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	m := newMac(t, bothAgents)
	m.install()
	for name, edit := range map[string][2]string{
		".zshenv":                              {"if [[ -r ~/.himem", "# if [[ -r ~/.himem"},
		".zlogin":                              {"if [[ -r ~/.himem", "[[ -n $OPENCODE ]] && if [[ -r ~/.himem"},
		".codex/AGENTS.md":                     {"Several coding agents", "My agents"},
		".claude/settings.json":                {`"timeout": 5`, `"timeout": 60`},
		"Library/LaunchAgents/dev.himem.plist": {"<integer>1<", "<integer>9<"},
	} {
		text := m.read(name)
		if !strings.Contains(text, edit[0]) {
			t.Fatalf("%q not in %s", edit[0], name)
		}
		m.write(filepath.Join(m.Home, name), strings.Replace(text, edit[0], edit[1], 1), 0o644)
	}
	tree := m.tree()
	if out := m.install(); strings.Count(out, " alone: it holds a himem entry that is not the one himem wrote. Delete ") != 5 {
		t.Errorf("install said\n%s", out)
	}
	m.same("install over edits", tree)

	out := m.uninstall()
	if strings.Count(out, "himem is still in ") != 5 || m.loaded {
		t.Errorf("job loaded %t, uninstall said\n%s", m.loaded, out)
	}
	// The hook that nobody edited goes.
	if text := m.read(".claude/settings.json"); !strings.Contains(text, `"timeout": 60`) || strings.Contains(text, "subagent-start") {
		t.Errorf("settings are %s", text)
	}
	for _, name := range []string{".zshenv", ".zlogin", ".codex/AGENTS.md", "Library/LaunchAgents/dev.himem.plist"} {
		if got := m.tree()["/"+name]; got != tree["/"+name] {
			t.Errorf("%s is %q", name, got)
		}
	}
}

func TestAPersonsChangesBetweenRunsStay(t *testing.T) {
	t.Parallel()
	const settings, agents, env = ".claude/settings.json", ".codex/AGENTS.md", ".zshenv"
	for name, test := range map[string]struct{ file, before, edit, want string }{
		"text below":            {agents, "a", "NOW\nb", "a\n\nb"},
		"text above":            {agents, "a\n", "b\nNOW", "b\na\n"},
		"line ends":             {agents, "a\nb\n", "CRLF", "a\r\nb\r\n"},
		"himem's text quoted":   {agents, "a\n", "NOW```\n" + codexText + "\n```\n", "SAME"},
		"replaced by its own":   {agents, "a", "new\n", "new\n"},
		"zsh replaced":          {env, "export A=1", "export B=2\n", "export B=2\n"},
		"zsh emptied":           {env, "export A=1", "", ""},
		"zsh continued":         {env, "", "[[ -n $OPENCODE ]] &&\n" + zshLine + "\nexport A=1\n", "SAME"},
		"zsh in an if":          {env, "", "if true; then\n" + zshLine + "\nfi\n", "SAME"},
		"zsh after a function":  {env, "", "f() {\n  a &&\n    b\n}\n" + zshLine + "\n", "f() {\n  a &&\n    b\n}\n"},
		"settings replaced":     {settings, "", `{"hooks":{"SessionStart":[],"SubagentStart":[]}}`, `{"hooks":{"SessionStart":[],"SubagentStart":[]}}`},
		"settings broken":       {settings, "{}", "NOW,", "SAME"},
		"settings in one line":  {settings, `{"a": 1, "hooks": {"SessionStart": []}}`, "COMPACT", `{"a":1,"hooks":{"SessionStart":[]}}`},
		"settings, only ours":   {settings, "", "COMPACT", ""},
		"settings with escapes": {settings, `{}`, "ESCAPED", "{}"},
	} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, install again %t", name, again), func(t *testing.T) {
				t.Parallel()
				m := newMac(t, map[string]string{".claude/x": "", ".codex/x": ""})
				path := filepath.Join(m.Home, test.file)
				if test.before != "" {
					m.write(path, test.before, 0o644)
				}
				m.install()
				text := strings.ReplaceAll(test.edit, "NOW", m.read(test.file))
				switch test.edit {
				case "CRLF":
					text = strings.ReplaceAll(m.read(test.file), "\n", "\r\n")
				case "COMPACT":
					var b bytes.Buffer
					if err := json.Compact(&b, []byte(m.read(test.file))); err != nil {
						t.Fatal(err)
					}
					text = b.String()
				case "ESCAPED":
					text = strings.ReplaceAll(m.read(test.file), " hook claude ", `\u0020hook\u0020claude `)
				}
				m.write(path, text, 0o644)
				if again {
					m.install()
				}
				out := m.uninstall()
				want := test.want
				if want == "SAME" {
					want = text
					if !strings.Contains(out, "himem is still in ~/"+test.file) {
						t.Errorf("uninstall said\n%s", out)
					}
				}
				if name == "settings, only ours" {
					if exists(path) {
						t.Errorf("%s is %q", path, m.read(test.file))
					}
				} else if got := m.read(test.file); got != want {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}

func TestAFileThatBecameALinkIsNotUnlinked(t *testing.T) {
	t.Parallel()
	m := newMac(t, map[string]string{".claude/x": "", ".codex/x": "", "dotfiles/x": ""})
	m.install()
	files := []string{".claude/settings.json", ".codex/AGENTS.md", ".zshenv", "Library/LaunchAgents/dev.himem.plist"}
	for _, name := range files {
		path, moved := filepath.Join(m.Home, name), filepath.Join(m.Home, "dotfiles", filepath.Base(name))
		if err := errorsOf(os.Rename(path, moved), os.Symlink(moved, path)); err != nil {
			t.Fatal(err)
		}
	}
	plist := m.plist()
	out := m.uninstall()
	for i, want := range []string{"{}\n", "", "", plist} {
		if got := m.read(files[i]); got != want {
			t.Errorf("%s is %q", files[i], got)
		}
		if info, err := os.Lstat(filepath.Join(m.Home, files[i])); err != nil || info.Mode().Type() != fs.ModeSymlink {
			t.Errorf("%s is no link any more, %v", files[i], err)
		}
	}
	if !strings.Contains(out, "himem is still in ~/Library/LaunchAgents/dev.himem.plist") {
		t.Errorf("uninstall said\n%s", out)
	}
}

func TestUninstallKeepsAStrangersFile(t *testing.T) {
	t.Parallel()
	m := newMac(t, nil)
	m.install()
	names := []string{
		"bin/himem.old", "bin/mine", "history.json.bak", "installed.json.himem-1x", "path.zsh.orig", "queue-notes", "run/12", "run/notes.txt",
	}
	for _, name := range names {
		m.write(m.at(name), "keep", 0o755)
	}
	if err := errorsOf(os.Symlink("../bin/mine", m.at("bin/tool")), os.Symlink("himem", m.at("bin/other"))); err != nil {
		t.Fatal(err)
	}
	m.install()
	want := "Left ~/.himem: it holds bin/himem.old, bin/mine, bin/other, bin/tool, " + strings.Join(names[2:], ", ") + ", which himem did not make."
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
	t.Parallel()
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

func TestABinaryPlist(t *testing.T) {
	t.Parallel()
	binary := func(m *mac) {
		if out, err := exec.Command("/usr/bin/plutil", "-convert", "binary1", m.plistPath()).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	t.Run("in a home that is not ASCII", func(t *testing.T) {
		t.Parallel()
		m := newMac(t, map[string]string{"jörg/.codex/x": ""})
		m.Home += "/jörg"
		m.ClaudeDir, m.CodexDir, m.ZshDir = m.Home+"/.claude", m.Home+"/.codex", m.Home
		m.install()
		binary(m)
		if out := m.uninstall(); m.loaded || !strings.Contains(out, "himem is still in ~/Library/LaunchAgents/dev.himem.plist") {
			t.Errorf("job loaded %t, uninstall said\n%s", m.loaded, out)
		}
	})
	t.Run("of someone else", func(t *testing.T) {
		t.Parallel()
		m := newMac(t, nil)
		m.write(m.plistPath(), strings.Replace(m.plist(), "/bin/himem<", "/bin/himem-mine<", 1), 0o644)
		binary(m)
		m.loaded = true
		if out := m.uninstall(); !m.loaded {
			t.Errorf("uninstall removed the job and said\n%s", out)
		}
	})
}

func TestAnotherHomesRecordIsNotRead(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
