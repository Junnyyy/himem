package sched

import "time"

const (
	patience   = 10 * time.Minute // a head waits no longer for jobs that have settled
	quick      = 10 * time.Second // a job that takes less may delay the head, on its budget
	leastDelay = 30 * time.Second // the smallest such budget
)

// Decide returns a verdict for each waiting job, in queue order.
func Decide(s Snapshot) []Decision {
	waiting := s.Turns.queue(s.Now, s.Machine, s.Jobs)
	if len(waiting) == 0 {
		return nil
	}
	l := measure(s)
	verdicts := make([]Decision, 0, len(waiting))
	blocked := make([]Job, 0, len(waiting))
	var h head
	for _, j := range waiting {
		d := Decision{PID: j.PID}
		if len(blocked) == 0 {
			d.Start, d.Reason = l.admitHead(j)
			d.Head = d.Start
		} else {
			d.Start, d.Reason, d.Delays = l.admitBehind(&h, j)
		}
		if d.Start {
			l.start(j)
		} else {
			blocked = append(blocked, j)
			d.Position = len(blocked)
			if d.Position == 1 {
				h = head{
					Job:    j,
					wait:   l.forecast(blocked)[0],
					budget: max(leastDelay, j.Estimate.Duration/4) - s.Turns.of(j).Delayed,
				}
			}
		}
		verdicts = append(verdicts, d)
	}
	waits := l.forecast(blocked)
	for i, d := range verdicts {
		if !d.Start {
			verdicts[i].Wait = waits[d.Position-1]
		}
	}
	return verdicts
}

// Room is the memory a new job may use.
func Room(s Snapshot) Bytes {
	l := measure(s)
	return l.room
}

// admitHead applies rules 1 to 3. The head may use what the lane holds, so that
// a stream of small jobs cannot block it.
func (l *load) admitHead(j Job) (start bool, why Reason) {
	lack := l.lack(j, l.lane)
	switch {
	case lack == "":
		return true, Fits
	case l.laneTakes(j):
		return true, Small
	case l.worthWaiting(l.now.Sub(j.Submitted)):
		return false, lack
	case l.progressing() > 0:
		return true, Settled
	}
	return true, Alone
}

// head is the blocked job that all others wait behind.
type head struct {
	Job
	wait   time.Duration // predicted, or zero
	budget time.Duration // left for short jobs that may delay it
}

// admitBehind applies rules 3 and 4 to a job behind the head. Delays is the PID of the head
// when the job uses its budget.
func (l *load) admitBehind(h *head, j Job) (start bool, why Reason, delays int) {
	lack := l.lack(j, lane{})
	longest := j.Estimate.longest()
	switch {
	case l.laneTakes(j):
		return true, Small, 0
	case lack != "":
		return false, lack, 0
	case longest > 0 && l.fitsAtMost(j):
		// Nobody can stop a job that passed and takes too long.
		if j.Estimate.runs() >= 2 && longest*5/4 <= h.wait {
			return true, Early, 0
		}
		if longest < quick && longest <= h.budget {
			h.budget -= longest
			return true, Early, h.PID
		}
	}
	if h.Session != j.Session && h.Submitted.After(j.Submitted) {
		return false, NotItsTurn, 0
	}
	return false, Behind, 0
}

// fitsAtMost reports whether j fits even if it needs all of its 30-day peak.
func (l *load) fitsAtMost(j Job) bool {
	j.Estimate.Memory = max(j.Estimate.Memory, j.Estimate.Most)
	return l.lack(j, lane{}) == ""
}

// forecast replays the queue against the usual run times. A wait is zero when it
// depends on a job whose end cannot be predicted.
func (l load) forecast(queue []Job) []time.Duration {
	waits := make([]time.Duration, len(queue))
	now := l.now
	l.ends = append([]end(nil), l.ends...)
	for i, j := range queue {
		for {
			if start, _ := l.admitHead(j); start {
				break
			}
			// A head that waits only for settled jobs starts when its patience ends.
			if release := j.Submitted.Add(patience); l.running[busy] == 0 && l.now.Before(release) &&
				(len(l.ends) == 0 || release.Before(l.ends[0].at)) {
				l.now = release
				continue
			}
			if len(l.ends) == 0 {
				return waits
			}
			l.finishNext()
		}
		waits[i] = l.now.Sub(now)
		l.start(j)
	}
	return waits
}
