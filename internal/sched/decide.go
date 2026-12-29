package sched

import "time"

const (
	noPassing  = 3 * time.Minute  // nothing passes a head that has waited this long
	passUnsure = time.Minute      // others may pass a head with no predicted start for this long
	quick      = 10 * time.Second // a job that takes less may pass any other head
	patience   = 10 * time.Minute // a head waits no longer for jobs that have settled
)

// Decide returns a verdict for each waiting job, in queue order.
func Decide(s Snapshot) []Decision {
	waiting := 0
	for _, j := range s.Jobs {
		if j.Waiting() {
			waiting++
		}
	}
	if waiting == 0 {
		return nil
	}

	l := measure(s)
	verdicts := make([]Decision, 0, waiting)
	queue := make([]Job, 0, waiting)
	var headWait time.Duration
	for _, j := range s.Jobs {
		if !j.Waiting() {
			continue
		}
		d := Decision{PID: j.PID}
		if len(queue) == 0 {
			d.Start, d.Reason = l.admitHead(j)
		} else {
			d.Start, d.Reason = l.admitBehind(queue[0], headWait, j)
		}
		if d.Start {
			l.start(j)
		} else {
			queue = append(queue, j)
			d.Position = len(queue)
			if d.Position == 1 {
				headWait = l.forecast(queue)[0]
			}
		}
		verdicts = append(verdicts, d)
	}
	waits := l.forecast(queue)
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

// admitBehind applies rules 3 and 4 to a job behind a blocked head.
func (l *load) admitBehind(head Job, headWait time.Duration, j Job) (start bool, why Reason) {
	lack := l.lack(j, lane{})
	switch {
	case l.laneTakes(j):
		return true, Small
	case lack != "":
		return false, lack
	case mayPass(l.now.Sub(head.Submitted), headWait, j.Estimate.Duration):
		return true, Early
	}
	return false, Behind
}

// mayPass takes the time the head has waited, its predicted further wait, and the
// usual run time of the job behind it. The last two are zero when unknown.
func mayPass(waited, headWait, usual time.Duration) bool {
	switch {
	case waited >= noPassing:
		return false
	case usual > 0 && usual < quick:
		return true
	case headWait == 0:
		return waited < passUnsure
	}
	return usual > 0 && usual*5/4 <= headWait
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
