package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const madeUpReport = "internal/top/testdata/golden/report-summary.txt"

func githooks(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../../.githooks")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func guarded(t *testing.T) string {
	t.Helper()
	repo, remote := clone(t), t.TempDir()
	git(t, remote, "init", "-q", "--bare")
	if err := hooks(io.Discard, repo); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "remote", "add", "origin", remote)
	write(t, filepath.Join(repo, "main.go"), "package main\n")
	git(t, repo, "add", "main.go")
	git(t, repo, "commit", "-q", "--no-verify", "-m", "start")
	git(t, repo, "push", "-q", "origin", "main")
	return repo
}

func refused(t *testing.T, repo string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "himem guard: these must not go into git") {
		t.Errorf("git %v: %v\n%s", args, err, out)
	}
}

func TestGuardRefuses(t *testing.T) {
	t.Parallel()
	run := state.Run{Command: "make", Submitted: afternoon, Run: sched.Run{Peak: sched.GiB, Duration: time.Minute}}
	report := reportText(t, made, nil, "", run)
	run.Wait = time.Minute
	saved, _, store, name := added(t, reportText(t, made, nil, "", run))
	_, waits, _ := strings.Cut(shown(t, store, name, ""), "\n\nLONGEST")
	_, row, _ := strings.Cut(report, "COMMAND\n")
	row, _, _ = strings.Cut(row, "\n")
	title, _, _ := strings.Cut(report, "\n")
	timeline := shown(t, store, name, "29 Dec 15:00")
	_, near, _ := strings.Cut(timeline, "\n")
	overview := shown(t, store, name, "")
	first, _, _ := strings.Cut(overview, "\n")
	bare, _, bareStore, bareName := added(t, title+"\nRUNS, x\n")
	_, table, _ := strings.Cut(report, "\nCOMMANDS, longest total time first\n")
	table, _, _ = strings.Cut(table, "\n")
	for file, text := range map[string]string{
		"report.md":                   report,
		`my "old" nötes.md`:           "notes\n\n" + lines(t, run),
		"docs/title.md":               title + "\n",
		"docs/table.md":               table + "\n",
		"escaped.go":                  "package main\n\nvar x = `" + strings.ReplaceAll(lines(t, run), `"`, `\"`) + "`\n",
		"docs/row.md":                 row + "\n",
		"docs/waits.md":               "LONGEST" + waits,
		"docs/time.md":                timeline,
		"docs/near.md":                near,
		"docs/nothing near.md":        shown(t, bareStore, bareName, "29 Dec 15:00"),
		"docs/first.md":               first + "\n",
		"docs/windows.md":             strings.ReplaceAll("LONGEST"+waits, "\n", "\r\n"),
		"docs/bare.md":                bare,
		madeUpReport:                  report,
		"log.tsv":                     "1\t2\t3\n",
		".claude/skills":              "notes\n",
		".claude/skills\nreport.gz":   "notes\n",
		".claude/skills/notes":        "notes\n",
		"deep/down/" + name + ".json": saved,
	} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			repo := guarded(t)
			head := git(t, repo, "rev-parse", "HEAD")
			write(t, filepath.Join(repo, file), text)

			git(t, repo, "add", "--intent-to-add", file)
			refused(t, repo, "commit", "-q", "-a", "-m", "all")
			refused(t, repo, "commit", "-q", "-m", "one path", file)
			git(t, repo, "add", file)
			refused(t, repo, "commit", "-q", "-m", "staged")
			if now := git(t, repo, "rev-parse", "HEAD"); now != head {
				t.Fatal("it was committed")
			}

			git(t, repo, "commit", "-q", "--no-verify", "-m", "past the hook")
			refused(t, repo, "push", "-q", "origin", "main")
			git(t, repo, "rm", "-q", file)
			git(t, repo, "commit", "-q", "-m", "take it out again")
			refused(t, repo, "push", "-q", "origin", "main")
			refused(t, repo, "push", "-q", "origin", "main:other")
		})
	}
}

func TestGuardCoversOlderBranches(t *testing.T) {
	t.Parallel()
	repo, tree := guarded(t), filepath.Join(t.TempDir(), "tree")
	git(t, repo, "worktree", "add", "-q", "-b", "older", tree)
	write(t, filepath.Join(tree, "sub", "log.tsv"), "1\t2\n")
	git(t, tree, "add", "-A")
	refused(t, filepath.Join(tree, "sub"), "commit", "-q", "-m", "a log")
	git(t, tree, "commit", "-q", "--no-verify", "-m", "past the hook")
	refused(t, tree, "push", "-q", "origin", "older")
}

func TestGuardLetsWorkThrough(t *testing.T) {
	t.Parallel()
	repo := guarded(t)
	fixture, err := os.ReadFile(filepath.Join("..", "..", madeUpReport))
	if err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{
		"a file.go": "package main\n", "docs/nötes.md": "# Notes\n", ".gitignore": "*.tsv\n", "install.sh": "echo\n",
		madeUpReport: string(fixture),
	} {
		write(t, filepath.Join(repo, file), text)
	}
	if err := os.Mkdir(filepath.Join(repo, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../.agents/skills", filepath.Join(repo, ".claude", "skills")); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "work")
	git(t, repo, "rm", "-q", "docs/nötes.md")
	git(t, repo, "commit", "-q", "-m", "delete")
	git(t, repo, "push", "-q", "origin", "main", "main:other")
	git(t, repo, "push", "-q", "origin", ":other")
}

func TestGuardLooksAtWhatGitSends(t *testing.T) {
	t.Parallel()
	report := reportText(t, made, nil, "", state.Run{Command: "make"})
	for name, hide := range map[string]func(repo string){
		"replaced object": func(repo string) {
			git(t, repo, "replace", git(t, repo, "rev-parse", "HEAD:report.md"), git(t, repo, "rev-parse", "HEAD:main.go"))
		},
		"stale record of the remote": func(repo string) {
			git(t, repo, "update-ref", "refs/remotes/origin/gone", "HEAD")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := guarded(t)
			write(t, filepath.Join(repo, "report.md"), report)
			git(t, repo, "add", "report.md")
			git(t, repo, "commit", "-q", "--no-verify", "-m", "past the hook")
			hide(repo)
			refused(t, repo, "push", "-q", "origin", "main")
		})
	}
}

func TestGuardFailsWhenItCannotLook(t *testing.T) {
	t.Parallel()
	repo := guarded(t)
	for _, args := range [][]string{nil, {"--no-such-option"}, {"no-such-commit"}} {
		cmd := exec.Command(filepath.Join(githooks(t), "guard"), args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("guard %q passed: %s", args, out)
		}
	}
	cmd := exec.Command(filepath.Join(githooks(t), "guard"), "HEAD")
	cmd.Dir = t.TempDir()
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Errorf("guard passed outside a repository: %s", out)
	}
}

func TestHistoryOfThisRepository(t *testing.T) {
	t.Parallel()
	guard := filepath.Join(githooks(t), "guard")
	shallow, err := exec.Command("git", "rev-parse", "--is-shallow-repository").Output()
	if err != nil || strings.TrimSpace(string(shallow)) != "false" {
		t.Skip("the history is not all here")
	}
	cmd := exec.Command(guard, "HEAD")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
