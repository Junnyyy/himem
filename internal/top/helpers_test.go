package top

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top/testdata/examples"
)

var (
	update = flag.Bool("update", false, "write the golden files")
	ansi   = flag.String("ansi", "", "a folder for the screens with their colours, which the golden files leave out")
)

var (
	noon = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	sam  = place{home: "/Users/sam", dir: "/Users/sam/code/himem"}
)

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs. If the new text is right, run go test ./internal/top -update.\ngot:\n%s\nwant:\n%s", name, got, want)
	}
}

// example passes through the file format, as the real thing does.
func example(t *testing.T, name string) state.State {
	t.Helper()
	data, err := json.Marshal(examples.All(noon)[name])
	if err != nil {
		t.Fatal(err)
	}
	s, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// himemDir returns a folder like ~/.himem with the given state.json. Nil data means no file.
func himemDir(t *testing.T, data []byte) string {
	t.Helper()
	dir := t.TempDir()
	if data != nil {
		if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func encode(t *testing.T, s state.State) []byte {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
