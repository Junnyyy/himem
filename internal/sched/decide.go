package sched

import "time"

const (
	patience   = 10 * time.Minute
	quick      = 10 * time.Second
	leastDelay = 30 * time.Second
)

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
		d := Decision{PID: j.PID, Room: l.room}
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

func Room(s Snapshot) Bytes {
	l := measure(s)
	return l.room
}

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

type head struct {
	Job
	wait   time.Duration
	budget time.Duration
}

func (l *load) admitBehind(h *head, j Job) (start bool, why Reason, delays int) {
	lack := l.lack(j, lane{})
	longest := j.Estimate.longest()
	switch {
	case l.laneTakes(j):
		return true, Small, 0
	case lack != "":
		return false, lack, 0
	case longest > 0 && l.fitsAtMost(j):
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

func (l *load) fitsAtMost(j Job) bool {
	j.Estimate.Memory = max(j.Estimate.Memory, j.Estimate.Most)
	return l.lack(j, lane{}) == ""
}

func (l load) forecast(queue []Job) []time.Duration {
	waits := make([]time.Duration, len(queue))
	now := l.now
	l.ends = append([]end(nil), l.ends...)
	for i, j := range queue {
		for {
			if start, _ := l.admitHead(j); start {
				break
			}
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
