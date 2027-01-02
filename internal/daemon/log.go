package daemon

import (
	"bytes"
	"encoding/json"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

func (j *job) logReading(r mac.Reading) {
	c := &j.log
	if j.firstReading == nil {
		j.firstReading = &r
		c.Free, c.LowestFree = r.Free, r.Free
		c.CompressorShare = r.CompressorShare
	}
	c.LowestFree = min(c.LowestFree, r.Free)
	c.SwapOut = r.SwapOut - j.firstReading.SwapOut
	c.HighestCompressorShare = max(c.HighestCompressorShare, r.CompressorShare)
	c.Pressure = max(c.Pressure, r.Pressure)
	c.Thermal = max(c.Thermal, r.Thermal)
}

func (s *server) record(j *job, now time.Time, run sched.Run) {
	row := j.log
	row.Build, row.PID = state.Build(), j.PID
	row.Submitted, row.Agent, row.Session, row.Command = j.Submitted, j.Agent, j.Session, j.Command
	row.Exit = j.exit
	row.Unscheduled = j.unscheduled
	if row.Stopped = j.Waiting(); row.Stopped {
		row.Wait = now.Sub(j.Submitted)
		row.Pressure, row.Thermal = s.machine.last.Pressure, s.machine.last.Thermal
	} else {
		row.Wait = j.Started.Sub(j.Submitted)
		if j.Decision.Start {
			row.StartReason, row.StartRoom = j.Decision.Reason, j.Decision.Room
		}
		row.Run, row.Growth = run, j.samples.growth
	}
	select {
	case s.log <- row:
	default:
	}
}

// recordLost writes before the next state replaces the one that names these runs. It can repeat after a crash at
// any point, because raising an estimate twice changes nothing and the log tells which runs it holds.
func (s *server) recordLost(saved state.State, lost []state.Job, now time.Time) {
	path := s.root + "/runs.jsonl"
	data, _ := readRuns(path)
	logged := map[state.RunID]bool{}
	for line := range bytes.Lines(data) {
		var r state.Run
		if json.Unmarshal(line, &r) == nil {
			logged[r.ID()] = true
		}
	}
	rows := make(chan state.Run, len(lost))
	for _, j := range lost {
		run := saved.Lose(j, s.booted)
		if logged[run.ID()] {
			continue
		}
		if !j.Waiting() && !run.Unscheduled && j.Keys.Command != "" {
			s.history.Raise(j.Keys, run.Run, s.machine.Machine, now)
			s.saveHistory = true
		}
		rows <- run
	}
	close(rows)
	if s.saveHistory {
		s.saveHistory = replace(s.root+"/history.json", s.history) != nil
	}
	writeRuns(path, rows)
}

const keepRuns = 2000

func writeRuns(path string, rows <-chan state.Run) {
	n := -1
	for row := range rows {
		if n < 0 {
			n = trim(path)
		}
		b, err := json.Marshal(row)
		if err != nil {
			continue
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0600)
		if err != nil {
			continue
		}
		var st unix.Stat_t
		if unix.Fstat(int(f.Fd()), &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFREG && st.Nlink == 1 {
			if _, err := f.Write(append(b, '\n')); err == nil {
				n++
			}
		}
		f.Close()
		if n >= keepRuns+64 {
			n = trim(path)
		}
	}
	if n > keepRuns {
		trim(path)
	}
}

func readRuns(path string) (data []byte, size int64) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, 0
	}
	buf := make([]byte, min(st.Size(), 4<<20))
	if _, err := f.ReadAt(buf, st.Size()-int64(len(buf))); err != nil {
		return nil, 0
	}
	return buf[:bytes.LastIndexByte(buf, '\n')+1], st.Size()
}

func trim(path string) int {
	data, size := readRuns(path)
	count := bytes.Count(data, []byte{'\n'})
	for count > keepRuns {
		data = data[bytes.IndexByte(data, '\n')+1:]
		count--
	}
	if int64(len(data)) != size {
		writeAtomic(path, data)
	}
	return count
}
