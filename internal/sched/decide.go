package sched

import "time"

// Decide returns a verdict for each waiting job, in queue order.
func Decide(s Snapshot) []Decision {
	room, running := Room(s), 0
	for _, j := range s.Jobs {
		if !j.Waiting() {
			running++
		}
	}
	var verdicts []Decision
	position := 0
	for _, j := range s.Jobs {
		if !j.Waiting() {
			continue
		}
		d := Decision{PID: j.PID}
		switch {
		case position > 0:
			d.Reason = Behind
		case !s.Machine.MemoryShort && j.Estimate.Memory <= room:
			d.Start, d.Reason = true, Fits
		case running == 0:
			d.Start, d.Reason = true, Alone
		default:
			d.Reason = NeedsMemory
		}
		if d.Start {
			room -= j.Estimate.Memory
			running++
		} else {
			position++
			d.Position = position
		}
		verdicts = append(verdicts, d)
	}
	return verdicts
}

// Room is the memory a new job may use.
func Room(s Snapshot) Bytes {
	room := s.Machine.Free - max(GiB, s.Machine.RAM/16)
	for _, j := range s.Jobs {
		if !j.Waiting() {
			room -= max(0, j.Estimate.Memory-j.Footprint)
		}
	}
	return room
}

// Expect predicts a command from its own record, then from its family's, then from the machine.
func Expect(m Machine, command, family Record, now time.Time) Estimate {
	for _, r := range []Record{command, family} {
		if len(r.Runs) == 0 {
			continue
		}
		last := r.Runs[len(r.Runs)-1]
		return Estimate{Memory: r.High * 11 / 10, Cores: last.Cores, Duration: last.Duration}
	}
	return Estimate{Memory: min(4*GiB, m.RAM*3/16), Cores: float64(m.CPUs) * 3 / 4}
}

// Add returns the record with one more finished run in it.
func (r Record) Add(run Run, m Machine, now time.Time) Record {
	if run.Peak > r.High {
		r.High, r.HighAt = run.Peak, now
	}
	if run.Clean {
		r.Runs = append(r.Runs[max(0, len(r.Runs)-4):len(r.Runs):len(r.Runs)], run)
	}
	return r
}
