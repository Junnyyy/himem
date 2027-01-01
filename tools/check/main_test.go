package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Junnyyy/himem/internal/words"
)

func TestCIRunsEveryCheckOnce(t *testing.T) {
	all, err := checks(nil)
	if err != nil {
		t.Fatal(err)
	}
	var ci []step
	for _, name := range []string{"race", "full"} {
		steps, err := checks([]string{name})
		if err != nil || len(steps) == 0 {
			t.Fatalf("%s: got %v, %v", name, steps, err)
		}
		ci = append(ci, steps...)
	}
	if !slices.Equal(ci, all) {
		t.Fatalf("CI runs %v, local check runs %v", ci, all)
	}
}

func TestCheckRejectsAnUnknownOrExtraArgument(t *testing.T) {
	for _, args := range [][]string{{""}, {"fast"}, {"race", "full"}} {
		if _, err := checks(args); err == nil || words.Denial.MatchString(err.Error()) {
			t.Errorf("check %q returned %v", args, err)
		}
	}
}

func TestFormatFailsOnAnUnformattedFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, s := range raceSteps {
		if s.name != "format" {
			continue
		}
		if out, err := s.run(); err != nil {
			t.Errorf("an empty folder: %v\n%s", err, out)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nvar  x = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.run(); err == nil {
			t.Error("it passed a file that gofmt would change")
		}
		return
	}
	t.Error("no step checks the format")
}
