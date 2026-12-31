package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFormatFailsOnAnUnformattedFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, s := range steps {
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
