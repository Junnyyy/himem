package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesThatAnEditWouldHarmAreLeft(t *testing.T) {
	t.Parallel()
	for want, harm := range map[string]func(path string) error{
		"several hard links": func(path string) error { return os.Link(path, path+".mine") },
		"read-only":          func(path string) error { return os.Chmod(path, 0o444) },
	} {
		for _, installed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, installed %t", want, installed), func(t *testing.T) {
				t.Parallel()
				m := newMac(t, map[string]string{".claude/settings.json": "{}"})
				path := m.ClaudeDir + "/settings.json"
				if installed {
					m.install()
				}
				if err := harm(path); err != nil {
					t.Fatal(err)
				}
				before := m.tree()["/.claude/settings.json"]
				run := m.install
				if installed {
					run = m.uninstall
				}
				if out := run(); !strings.Contains(out, "Left ~/.claude/settings.json alone: ") || !strings.Contains(out, want) {
					t.Errorf("himem said\n%s", out)
				}
				if got := m.tree()["/.claude/settings.json"]; got != before {
					t.Errorf("settings became %s", got)
				}
			})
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
