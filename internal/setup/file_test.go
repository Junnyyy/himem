package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	for end := time.Now().Add(5 * time.Second); ; {
		if staged, _ := filepath.Glob(filepath.Dir(m.Home) + "/*/old.himem-*"); len(staged) > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("no temporary file, %v", <-done)
		}
	}
	if err := os.Rename(m.Home+"/link2", link); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "changed while himem was working") {
		t.Errorf("swap gave %v", err)
	}
	if m.read("old") != "{}" || m.read("new") != "{}" {
		t.Error("a file was written")
	}
}
