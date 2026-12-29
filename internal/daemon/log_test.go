package daemon

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/state"
)

func TestCalibration(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/runs.jsonl"
	if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	rows := make(chan state.Run, keepRuns+80)
	for i := range cap(rows) {
		rows <- state.Run{Wait: time.Duration(i)}
	}
	close(rows)
	writeRuns(path, rows)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
	if len(lines) != keepRuns {
		t.Fatal(len(lines))
	}
	for i, b := range lines {
		var c state.Run
		if err := json.Unmarshal(b, &c); err != nil || c.Wait != time.Duration(i+80) {
			t.Fatal(i, c, err)
		}
	}
}

func TestCalibrationDoesNotBlock(t *testing.T) {
	path := t.TempDir() + "/runs.jsonl"
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	s := server{log: make(chan state.Run, 1)}
	j := new(job)
	j.Started = time.Now()
	s.record(j, time.Now())
	s.record(j, time.Now())
	close(s.log)
	writeRuns(path, s.log)
}
