package sched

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
