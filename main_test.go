package main

import (
	"os"
	"path/filepath"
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
