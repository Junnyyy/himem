package setup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/words"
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

func TestSwapRecoversAnEditorSave(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"replace", "remove"} {
		for _, edit := range []string{"save", "same bytes", "in place", "link", "hard link", "newer save", "closed folder"} {
			t.Run(action+"/"+edit, func(t *testing.T) {
				name := "settings"
				if edit == "closed folder" {
					name = "sandbox settings"
				}
				m := newMac(t, map[string]string{name: "old"})
				path := m.Home + "/" + name
				temp := path + ".himem-1"
				info := func(name string) os.FileInfo {
					t.Helper()
					f, err := os.Lstat(name)
					if err != nil {
						t.Fatal(err)
					}
					return f
				}
				before := info(path)
				save := func(text string) {
					t.Helper()
					m.write(path+".editor", text, 0o640)
					if err := os.Rename(path+".editor", path); err != nil {
						t.Fatal(err)
					}
				}
				switch edit {
				case "same bytes":
					save("old")
				case "in place":
					m.write(path, "saved", 0o644)
				case "link":
					if err := errorsOf(os.Rename(path, path+".mine"), os.Symlink("settings.mine", path)); err != nil {
						t.Fatal(err)
					}
				case "hard link":
					if err := os.Link(path, path+".mine"); err != nil {
						t.Fatal(err)
					}
				default:
					save("saved")
				}
				want := m.tree()
				var staged os.FileInfo
				if action == "replace" {
					m.write(temp, "himem", 0o600)
					staged = info(temp)
					if err := unix.RenamexNp(temp, path, unix.RENAME_SWAP); err != nil {
						t.Fatal(err)
					}
				} else if err := unix.RenamexNp(path, temp, unix.RENAME_EXCL); err != nil {
					t.Fatal(err)
				}
				switch edit {
				case "newer save":
					save("newer")
					want = m.tree()
				case "closed folder":
					if err := os.Chmod(m.Home, 0o555); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(m.Home, 0o755) })
					want = m.tree()
				}
				err := finishSwap(path, path, temp, content{true, "old"}, before, staged)
				if err == nil || !strings.Contains(err.Error(), "changed while himem was working") || words.Denial.MatchString(err.Error()) {
					t.Fatalf("editing gave %v", err)
				}
				if edit == "newer save" || edit == "closed folder" {
					if !strings.Contains(err.Error(), shownPath(path)+" changed") || !strings.Contains(err.Error(), "there or in "+shownPath(temp)) {
						t.Errorf("did not name both files: %v", err)
					}
				}
				m.same("after the conflict", want)
				if edit == "hard link" && !os.SameFile(info(path), info(path+".mine")) {
					t.Error("the hard links were parted")
				}
				if edit == "link" && action == "remove" {
					if err := swap(path, content{true, "old"}, content{}, 0); err == nil {
						t.Fatal("removal accepted a symbolic link")
					}
					m.same("after retry", want)
				}
			})
		}
	}
}

func TestSwapNamesTheFileItCouldNotRemove(t *testing.T) {
	t.Parallel()
	const name = "sandbox/Settings Landlock"
	m := newMac(t, map[string]string{name: "old"})
	path := m.Home + "/" + name
	temp := path + ".himem-1"
	dir := filepath.Dir(path)
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errorsOf(os.Rename(path, temp), os.Chmod(dir, 0o555)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	err = finishSwap(path, path, temp, content{true, "old"}, before, nil)
	if err == nil || !strings.Contains(err.Error(), shownPath(temp)) || words.Denial.MatchString(err.Error()) {
		t.Fatalf("cleanup gave %v", err)
	}
	if text := m.read(name + ".himem-1"); text != "old" {
		t.Errorf("kept %q, want old", text)
	}
	m.nameStrays([]target{{path, "claude"}})
	if out := m.out.String(); words.Denial.MatchString(out) || !strings.Contains(out, m.short(temp)) {
		t.Errorf("unexpected advice about the copy: %q", out)
	}
	for _, arg := range []string{shownPath(temp), m.short(temp)} {
		for _, option := range []string{"rcquotes", "norcquotes"} {
			cmd := exec.Command("/bin/zsh", "-f", "-o", option, "-c", "print -rn -- "+arg)
			cmd.Env = []string{"HOME=" + m.Home, "ZDOTDIR=" + m.Home}
			if out, err := cmd.Output(); err != nil || string(out) != temp {
				t.Errorf("with %s, zsh read %q as %q, want %q: %v", option, arg, out, temp, err)
			}
		}
	}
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
