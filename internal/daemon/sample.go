package daemon

import (
	"os"
	"slices"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const (
	window     = 15 * time.Second
	swapWindow = 20 * time.Second
	often      = 2 * time.Second
	seldom     = 30 * time.Second
	resting    = 2 * time.Minute
	longGap    = 5 * time.Second
)

var startup = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, time.Second}

type swapPoint struct {
	at    time.Time
	bytes sched.Bytes
}

type machine struct {
	sched.Machine
	last           mac.Reading
	swap           []swapPoint
	swapping, busy bool
}

func (m *machine) update(now time.Time, r mac.Reading) {
	for len(m.swap) > 1 && now.Sub(m.swap[0].at) > swapWindow {
		m.swap = m.swap[1:]
	}
	current := len(m.swap) > 0 && now.Sub(m.swap[0].at) <= swapWindow
	m.busy = current && r.BusySince(m.last) >= .9
	// Normal pressure permits background swap housekeeping. Start a new
	// baseline so a later warning cannot charge it to a build.
	if r.Pressure == mac.PressureNormal {
		m.swap = m.swap[:0]
	}
	m.swap = append(m.swap, swapPoint{now, r.SwapOut})
	delta := r.SwapOut - m.swap[0].bytes
	if span := now.Sub(m.swap[0].at); span > swapWindow {
		delta = sched.Bytes(float64(delta) * swapWindow.Seconds() / span.Seconds())
	}
	m.swapping = delta >= 256*sched.MiB || m.swapping && delta >= 128*sched.MiB
	m.MemoryShort = r.Pressure == mac.PressureCritical || r.Pressure == mac.PressureWarning && m.swapping
	m.Hot = r.ThermalKnown && r.Thermal >= mac.ThermalTrapping
	m.Free = r.Free
	m.last = r
}

type interval struct {
	from, to    time.Time
	cpu, demand time.Duration
	input       sched.Bytes
	unwatched   bool
}

type samples struct {
	last                                             time.Time
	previous                                         map[mac.ID]mac.Usage
	owed                                             map[mac.ID]time.Duration
	recent                                           []interval
	freeAtNormal, growthBase, unexplained, elsewhere sched.Bytes
	work, cpu                                        time.Duration
	growth                                           []state.Growth
	restarted                                        time.Time
	demandBefore, demandMeasured                     float64
	busy, missed, stalled                            bool
}

func (s *samples) late(j *state.Job, now, due time.Time) {
	s.missed = true
	// Go's clock pauses while the Mac sleeps, so only the time until the sample was due is certain to have been watched.
	j.GrewAt = now.Add(-max(0, due.Sub(j.GrewAt)))
	if s.last.IsZero() {
		s.last = j.Started
	}
	progressedSince := j.ProgressAt.After(s.restarted)
	if now.Round(0).Sub(due.Round(0)) >= longGap && progressedSince {
		s.stalled = true
		s.watchAgain(j, now)
	}
}

func (s *samples) restart(j *state.Job, now time.Time) {
	s.missed = true
	s.last = time.Time{}
	s.demandMeasured = j.Demand
	s.recent = []interval{{from: now.Add(-2 * window), to: now.Add(-window), demand: time.Duration(j.Demand * float64(window))}}
	s.watchAgain(j, now)
}

func (s *samples) watchAgain(j *state.Job, now time.Time) {
	s.restarted, s.demandBefore = now, s.demandMeasured
	j.ProgressAt = now
}

// A parent reports CPU time for children it reaps, including those that ran
// between samples. Subtract any child CPU time we already counted.
func (s *samples) collected(next map[mac.ID]mac.Usage) {
	living := make(map[int]mac.ID, len(next))
	for id := range next {
		living[id.PID] = id
	}
	owed := make(map[mac.ID]time.Duration)
	for id, time := range s.owed {
		if _, lives := next[id]; lives && time > 0 {
			owed[id] = time
		}
	}
	for id, old := range s.previous {
		if _, lives := next[id]; lives {
			continue
		}
		if parent, ok := living[old.Parent]; ok {
			owed[parent] += old.CPU + old.Children
		}
	}
	s.owed = owed
}

func (s *samples) observe(j *state.Job, now time.Time, cpus int, tree []mac.Usage) {
	if s.last.IsZero() {
		s.last = j.Started
		if !s.restarted.IsZero() {
			s.last = now
		}
	}
	i := interval{from: s.last, to: now, unwatched: s.stalled}
	s.stalled = false
	next := make(map[mac.ID]mac.Usage, len(tree))
	for _, u := range tree {
		next[u.ID] = u
	}
	s.collected(next)
	j.Footprint = 0
	for _, u := range tree {
		old := s.previous[u.ID]
		cpu, children := max(0, u.CPU-old.CPU), max(0, u.Children-old.Children)
		if owed := min(children, s.owed[u.ID]); owed > 0 {
			s.owed[u.ID] -= owed
			children -= owed
		}
		i.cpu += cpu + children
		// Runnable includes time on a CPU. Summing the two would count it twice.
		i.demand += max(cpu, u.Runnable-old.Runnable) + children
		// A page-in can also appear in the disk counters.
		pages := sched.Bytes(u.PageIns-min(u.PageIns, old.PageIns)) * sched.Bytes(os.Getpagesize())
		i.input += max(pages, u.Disk-old.Disk)
		j.Highest = max(j.Highest, u.Highest)
		j.Footprint += u.Footprint
	}
	s.previous = next
	s.last = now
	j.Highest = max(j.Highest, j.Footprint)
	s.cpu += i.cpu
	if j.Highest > s.growthBase && j.Highest-s.growthBase >= s.growthBase/20 {
		j.GrewAt = now
		s.growthBase = j.Highest
		s.grew(state.Growth{After: now.Sub(j.Started), CPU: s.cpu, Highest: j.Highest})
	}
	s.work += i.demand
	if !now.After(i.from) {
		return
	}
	seconds := now.Sub(i.from).Seconds()
	s.busy = progress(i.demand.Seconds()/seconds, float64(i.input)/seconds)
	s.recent = append(s.recent, i)
	windowStart := now.Add(-window)
	s.forget(windowStart)
	var cpu, demand, input float64
	var span time.Duration
	for _, p := range s.recent {
		if !p.to.After(windowStart) {
			continue
		}
		span = max(span, min(window, now.Sub(p.from)))
		fraction := min(1, float64(p.to.Sub(windowStart))/float64(p.to.Sub(p.from)))
		cpu += float64(p.cpu) * fraction
		demand += float64(p.demand) * fraction
		input += float64(p.input) * fraction
	}
	j.Cores = cpu / float64(span)
	j.Demand = demand / float64(span)
	j.Slowed = j.Demand >= .1 && j.Cores < min(j.Demand, float64(cpus))*.5
	progressed := progress(j.Demand, input/span.Seconds())
	// CPU time used during a stall shows that a job is busy. CPU time not used shows nothing, because the whole Mac may have been stuck.
	s.demandMeasured = max(j.Demand, s.demandWhileWatched())
	j.Demand = s.demandMeasured
	justRestarted := now.Sub(s.restarted) < window
	if justRestarted {
		j.Demand = max(j.Demand, s.demandBefore)
		progressed = progressed || s.busy
	}
	if progressed {
		j.ProgressAt = now
	} else if span == window && !justRestarted && j.ProgressAt.After(windowStart) {
		j.ProgressAt = windowStart
	}
}

func (s *samples) forget(windowStart time.Time) {
	var watched time.Duration
	for n, p := range slices.Backward(s.recent) {
		if watched >= window && !p.to.After(windowStart) {
			s.recent = s.recent[n+1:]
			return
		}
		if !p.unwatched {
			watched += p.to.Sub(p.from)
		}
	}
}

func (s *samples) demandWhileWatched() float64 {
	var demand float64
	var watched time.Duration
	for _, p := range slices.Backward(s.recent) {
		if length := p.to.Sub(p.from); !p.unwatched {
			part := min(length, window-watched)
			demand += float64(p.demand) * float64(part) / float64(length)
			watched += part
		}
	}
	return demand / float64(max(1, watched))
}

func (s *samples) grew(step state.Growth) {
	if n := len(s.growth); n > 1 && s.growth[n-1].Highest < s.growth[n-2].Highest*3/2 {
		s.growth = s.growth[:n-1]
	}
	s.growth = append(s.growth, step)
}

func progress(cores, bytesPerSecond float64) bool { return cores >= .1 || bytesPerSecond >= 1e6 }

func (s *samples) outside(fall, growth sched.Bytes) {
	s.unexplained += fall - growth
	s.elsewhere = max(s.elsewhere, s.unexplained)
}

func (s *samples) result(j state.Job, now time.Time, clean bool, m sched.Machine) sched.Run {
	duration := max(time.Nanosecond, now.Sub(j.Started))
	peak := j.Highest
	if peak == 0 {
		peak = m.RAM / 64
	}
	return sched.Run{Peak: peak, Elsewhere: s.elsewhere, Cores: float64(s.work) / float64(duration), Duration: duration, Clean: clean}
}
