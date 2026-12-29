package daemon

import (
	"bytes"
	"encoding/json"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/sched"
)

// calibration is a value copy. The disk writer never sees the queue or a
// mutable job. A stalled disk can cost observations, never a start.
type calibration struct {
	Command, Family string
	First           bool
	Estimate        sched.Estimate
	sched.Run
	Wait                    time.Duration
	Exit                    int
	Concurrent              bool
	Pressure                uint32
	Thermal                 uint64
	Incomplete, Unscheduled bool
}

func (s *server) record(j *job, now time.Time) {
	if j.Waiting() {
		return
	}
	row := j.calibration
	row.Command = j.Command
	row.Pressure = max(row.Pressure, s.machine.last.Pressure)
	row.Thermal = max(row.Thermal, s.machine.last.Thermal)
	row.Run = j.samples.result(j.Job, now, j.exit == 0, s.machine.Machine)
	row.Wait = j.Started.Sub(j.Submitted)
	row.Exit = j.exit
	row.Incomplete = j.samples.missed
	row.Unscheduled = j.unscheduled
	select {
	case s.log <- row:
	default:
	}
}

const keepRuns = 2000

func writeRuns(path string, rows <-chan calibration) {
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

// Compact in batches and once on idle exit. Only read the tail, even if
// another version left an oversized file.
func trim(path string) int {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return 0
	}
	size := min(st.Size(), 4<<20)
	buf := make([]byte, size)
	if _, err := f.ReadAt(buf, st.Size()-size); err != nil {
		return 0
	}
	data := buf[:bytes.LastIndexByte(buf, '\n')+1]
	count := bytes.Count(data, []byte{'\n'})
	for count > keepRuns {
		data = data[bytes.IndexByte(data, '\n')+1:]
		count--
	}
	if int64(len(data)) != st.Size() {
		writeAtomic(path, data)
	}
	return count
}
