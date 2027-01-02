package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoWaitingProcessQueries(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if bytes.Contains(src, []byte("kern.proc.")) || bytes.Contains(src, []byte(`"kern.proc"`)) || bytes.Contains(src, []byte("SysctlKinfoProc")) {
			t.Errorf("%s: kern.proc.* can wait indefinitely for a process stuck in posix_spawn", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
