package daemon

import (
	"os"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
)

const (
	window = 15 * time.Second
	often  = 2 * time.Second
	seldom = 30 * time.Second // between samples when every job has been idle for the time of resting
	// A wait for a lock or a download is often shorter than this, and the work after it matters.
	resting = 2 * time.Minute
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
	for len(m.swap) > 0 && now.Sub(m.swap[0].at) > 20*time.Second {
		m.swap = m.swap[1:]
	}
	if len(m.swap) > 0 {
		m.busy = r.BusySince(m.last) >= .9
	} else {
		m.busy = false
	}
	// Normal pressure permits background swap housekeeping. Start a new
	// baseline so a later warning cannot charge it to a build.
	if r.Pressure == mac.PressureNormal {
		m.swap = m.swap[:0]
	}
	m.swap = append(m.swap, swapPoint{now, r.SwapOut})
	delta := r.SwapOut - m.swap[0].bytes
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
}

type samples struct {
	last                                     time.Time
	previous                                 map[mac.ID]mac.Usage
	recent                                   []interval
	free, growthBase, unexplained, elsewhere sched.Bytes
	work                                     time.Duration
	missed                                   bool
	busy                                     bool // in the last interval
}

// observe takes the tree of j. A short-lived child is seen only in what its parent waited for, so
// that counts too, without what earlier samples saw of the children that are gone.
func (s *samples) observe(j *state.Job, now time.Time, cpus int, tree []mac.Usage) {
	if s.last.IsZero() {
		s.last = j.Started
	}
	i := interval{from: s.last, to: now}
	next := make(map[mac.ID]mac.Usage, len(tree))
	j.Footprint = 0
	var reaped time.Duration
	for _, u := range tree {
		old := s.previous[u.ID]
		cpu := max(0, u.CPU-old.CPU)
		i.cpu += cpu
		reaped += max(0, u.Children-old.Children)
		// Runnable includes time on a CPU. Summing the two would count it twice.
		i.demand += max(cpu, u.Runnable-old.Runnable)
		// A page-in can also appear in the disk counters.
		pages := sched.Bytes(u.PageIns-min(u.PageIns, old.PageIns)) * sched.Bytes(os.Getpagesize())
		i.input += max(pages, u.Disk-old.Disk)
		j.Highest = max(j.Highest, u.Highest)
		j.Footprint += u.Footprint
		next[u.ID] = u
	}
	for id, old := range s.previous {
		if _, lives := next[id]; !lives {
			reaped -= old.CPU + old.Children
		}
	}
	i.cpu += max(0, reaped)
	i.demand += max(0, reaped)
	s.previous = next
	s.last = now
	j.Highest = max(j.Highest, j.Footprint)
	if j.Highest > s.growthBase && j.Highest-s.growthBase >= s.growthBase/20 {
		j.GrewAt = now
		s.growthBase = j.Highest
	}
	if !now.After(i.from) {
		return
	}
	s.work += i.demand
	seconds := now.Sub(i.from).Seconds()
	s.busy = progress(i.demand.Seconds()/seconds, float64(i.input)/seconds)
	s.recent = append(s.recent, i)
	cut := now.Add(-window)
	for len(s.recent) > 0 && !s.recent[0].to.After(cut) {
		s.recent = s.recent[1:]
	}
	// Weight the part of the oldest interval that is inside the window.
	var cpu, demand, input float64
	for _, p := range s.recent {
		fraction := min(1, float64(p.to.Sub(cut))/float64(p.to.Sub(p.from)))
		cpu += float64(p.cpu) * fraction
		demand += float64(p.demand) * fraction
		input += float64(p.input) * fraction
	}
	span := min(window, now.Sub(s.recent[0].from))
	j.Cores = cpu / float64(span)
	j.Demand = demand / float64(span)
	j.Slowed = j.Demand >= .1 && j.Cores < min(j.Demand, float64(cpus))*.5
	if progress(j.Demand, input/span.Seconds()) {
		j.ProgressAt = now
	} else if span == window && j.ProgressAt.After(cut) {
		// The scheduler already gives ProgressAt a full window of grace.
		// A rolling average below threshold must not buy a second window.
		j.ProgressAt = cut
	}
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
