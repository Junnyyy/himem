package main

import (
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandsAreNamedSoThatTheyRun(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const text = "Run `himem install`. himem is `cargo test` again"
	for exe, want := range map[string]string{
		home + "/.himem/bin/himem": "Run `~/.himem/bin/himem install`. himem is `cargo test` again",
		home + "/my code/himem":    "Run `~/my\\ code/himem install`. himem is `cargo test` again",
		"/opt/himem":               "Run `/opt/himem install`. himem is `cargo test` again",
	} {
		t.Setenv("PATH", "/usr/bin:/bin")
		if got := (named{exe, home}).in(text); got != want {
			t.Errorf("%s: %s", exe, got)
		}
	}

	dir := home + "/.himem/bin"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/himem", nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if got := (named{dir + "/himem", home}).in(text); got != text {
		t.Errorf("an agent has himem in its path: %s", got)
	}
	if got := (named{home + "/new/himem", home}).in(text); got == text {
		t.Error("the himem in the path is another one")
	}
}

func TestReportNamesCommandsSoThatTheyRun(t *testing.T) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", "/usr/bin:/bin")
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "ZDOTDIR"} {
		t.Setenv(name, "")
	}
	out, err := os.Create(filepath.Join(t.TempDir(), "report"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	args, stdout := os.Args, os.Stdout
	os.Args, os.Stdout = []string{"himem", "report"}, out
	err = run()
	os.Args, os.Stdout = args, stdout
	if err != nil {
		t.Fatal(err)
	}

	report, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if want := "himem is not installed. Run `" + exe + " install`."; !strings.Contains(string(report), want) {
		t.Errorf("no %q in\n%s", want, report)
	}
}

func TestVersionPrintsTheVersionOfTheBuild(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "himem")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	info, err := buildinfo.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"version", "--version"} {
		out, err := exec.Command(bin, command).CombinedOutput()
		if err != nil || string(out) != info.Main.Version+"\n" {
			t.Errorf("%s: %q, %v, want %q", command, out, err, info.Main.Version)
		}
	}
}
