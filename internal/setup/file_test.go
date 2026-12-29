package setup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Each obstacle is lifted by the command that himem prints. Until then install leaves the file
// alone, and uninstall keeps its record.
func TestObstacles(t *testing.T) {
	t.Parallel()
	const file, folder = ".claude/settings.json", ".claude"
	flag := func(flag int) func(string) error {
		return func(path string) error { return unix.Chflags(path, flag) }
	}
	mode := func(mode os.FileMode) func(string) error {
		return func(path string) error { return os.Chmod(path, mode) }
	}
	deny := func(what string) func(string) error {
		return func(path string) error { return exec.Command("/bin/chmod", "+a", "everyone deny "+what, path).Run() }
	}
	for name, test := range map[string]struct {
		path string
		harm func(path string) error
		why  string
		cure string // the start of the command, or nothing if a person has to do it by hand
	}{
		"locked file":                  {file, flag(unix.UF_IMMUTABLE), "it is locked", "chflags "},
		"append-only file":             {file, flag(unix.UF_APPEND), "it is locked", "chflags "},
		"read-only file":               {file, mode(0o444), "it is read-only", "chmod u+w "},
		"file that denies write":       {file, deny("write"), "it has an access list", "chmod -N "},
		"file that denies delete":      {file, deny("delete"), "it has an access list", "chmod -N "},
		"file with two hard links":     {file, func(path string) error { return os.Link(path, path+".mine") }, "it has several hard links", ""},
		"locked folder":                {folder, flag(unix.UF_IMMUTABLE), "its folder is locked", "chflags "},
		"append-only folder":           {folder, flag(unix.UF_APPEND), "its folder is locked", "chflags "},
		"read-only folder":             {folder, mode(0o555), "its folder is read-only", "chmod u+w "},
		"folder that denies add_file":  {folder, deny("add_file"), "its folder has an access list", "chmod -N "},
		"folder that denies to delete": {folder, deny("delete_child"), "its folder has an access list", "chmod -N "},
	} {
		for _, installed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, installed %t", name, installed), func(t *testing.T) {
				t.Parallel()
				m := newMac(t, map[string]string{file: "{}", ".codex/AGENTS.md": "# Mine\n"})
				path := filepath.Join(m.Home, test.path)
				t.Cleanup(func() {
					_ = unix.Chflags(path, 0)
					_ = exec.Command("/bin/chmod", "-N", path).Run()
					_ = os.Chmod(path, 0o755)
				})
				before := m.tree()
				if installed {
					m.install()
				}
				if err := test.harm(path); err != nil {
					t.Fatal(err)
				}
				text := m.read(file)
				if installed {
					m.out.Reset()
					err := m.Uninstall()
					if err == nil || !strings.Contains(err.Error(), "~/"+file+": "+test.why) || !strings.Contains(err.Error(), "himem is still installed") || !exists(m.at(recordName)) {
						t.Fatalf("record there %t, uninstall gave %v", exists(m.at(recordName)), err)
					}
					_, _ = m.out.WriteString(err.Error())
				} else if out := m.install(); !strings.Contains(out, "Left ~/"+file+" alone: "+test.why) {
					t.Fatalf("install said\n%s", out)
				}
				if now := m.read(file); now != text {
					t.Errorf("the file became %q", now)
				}
				if test.cure != "" {
					m.shell(test.cure)
				} else if err := os.Remove(path + ".mine"); err != nil {
					t.Fatal(err)
				}
				if !installed {
					if out := m.install(); !strings.Contains(out, "Added himem to ~/"+file) {
						t.Errorf("after the cure, install said\n%s", out)
					}
				}
				m.uninstall()
				m.same("uninstall", before)
			})
		}
	}
}

// The folder of a link can be on a disk that is away. The entry in it comes back with the disk.
func TestUninstallWaitsForALinkedFolder(t *testing.T) {
	t.Parallel()
	m := newMac(t, map[string]string{"disk/claude/settings.json": "{}"})
	if err := os.Symlink("disk/claude", m.ClaudeDir); err != nil {
		t.Fatal(err)
	}
	before := m.tree()
	m.install()
	move := func(from, to string) {
		if err := os.Rename(m.Home+"/"+from, m.Home+"/"+to); err != nil {
			t.Fatal(err)
		}
	}
	move("disk", "away")
	if err := m.Uninstall(); err == nil || !strings.Contains(err.Error(), "/.claude is a link to something that is missing") || !exists(m.at(recordName)) {
		t.Errorf("record there %t, uninstall gave %v", exists(m.at(recordName)), err)
	}
	move("away", "disk")
	m.uninstall()
	m.same("uninstall", before)
}

// An agent runs himem in a sandbox. No change of the file would help there.
func TestAClosedProcessIsNotTheFilesFault(t *testing.T) {
	if path := os.Getenv("HIMEM_TEST_CLOSED"); path != "" {
		fmt.Println(editable(path))
		return
	}
	t.Parallel()
	const profile = "(version 1)(allow default)(deny file-write*)"
	if err := exec.Command("/usr/bin/sandbox-exec", "-p", profile, "/usr/bin/true").Run(); err != nil {
		t.Skip("in a sandbox already: ", err)
	}
	m := newMac(t, map[string]string{".zshenv": "export A=1\n"})
	cmd := exec.Command("/usr/bin/sandbox-exec", "-p", profile, os.Args[0], "-test.run", "^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "HIMEM_TEST_CLOSED="+m.Home+"/.zshenv")
	if out, err := cmd.CombinedOutput(); !strings.HasPrefix(string(out), "it is closed to this process\n") {
		t.Errorf("%v %s", err, out)
	}
}

func TestRightsThatHimemDoesNotNeed(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{"everyone deny add_subdirectory", "everyone allow add_file,delete_child"} {
		m := newMac(t, map[string]string{".claude/settings.json": "{}"})
		if out, err := exec.Command("/bin/chmod", "+a", rule, m.ClaudeDir).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if strings.Contains(rule, "allow") { // the list gives what the mode does not
			_ = os.Chmod(m.ClaudeDir, 0o555)
			t.Cleanup(func() { _ = os.Chmod(m.ClaudeDir, 0o755) })
		}
		if out := m.install(); !strings.Contains(out, "Added himem to ~/.claude/settings.json") {
			t.Errorf("%s: install said\n%s", rule, out)
		}
	}
}

func TestSpecialModeBitsStay(t *testing.T) {
	t.Parallel()
	m := newMac(t, map[string]string{".claude/settings.json": "{}"})
	if err := os.Chmod(m.ClaudeDir+"/settings.json", os.ModeSticky|0o640); err != nil {
		t.Fatal(err)
	}
	before := m.tree()
	m.install()
	if got := m.tree()["/.claude/settings.json"]; !strings.HasPrefix(got, "trw-r-----") {
		t.Errorf("after install the settings are %s", got)
	}
	m.uninstall()
	m.same("uninstall", before)
}

func TestSwapDoesNotFollowALinkThatMoved(t *testing.T) {
	t.Parallel()
	for try := range 10 {
		m := newMac(t, map[string]string{"old": "{}", "new": "{}"})
		link := m.Home + "/link"
		if err := errorsOf(os.Symlink("old", link), os.Symlink("new", m.Home+"/link2")); err != nil {
			t.Fatal(err)
		}
		// The text is long, so that the link can move while swap writes it.
		done := make(chan error, 1)
		go func() {
			done <- swap(link, content{true, "{}"}, content{true, strings.Repeat(" ", 32<<20)}, 0o600)
		}()
		staged := func() bool { found, _ := filepath.Glob(filepath.Dir(m.Home) + "/*/old.himem-*"); return len(found) > 0 }
		for !staged() && len(done) == 0 {
		}
		if err := os.Rename(m.Home+"/link2", link); err != nil {
			t.Fatal(err)
		}
		late := !staged() // swap had ended, or was past its last look
		err := <-done
		if m.read("new") != "{}" {
			t.Fatal("swap wrote to the file that the link leads to now")
		}
		if late && err == nil {
			t.Logf("try %d: the link moved too late", try)
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "changed while himem was working") || m.read("old") != "{}" {
			t.Errorf("swap gave %v", err)
		}
		return
	}
	t.Error("the link never moved while swap was writing")
}
