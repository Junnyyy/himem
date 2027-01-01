package main

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
)

// A longer gap is taken for a person's, so the next command keeps its time of day.
const longestThought = time.Minute

type task struct {
	entry
	keys      sched.Keys
	delegates bool
	after     int
	gap       time.Duration
}

func (t task) started() time.Time { return t.Submitted.Add(t.Wait) }
func (t task) ended() time.Time   { return t.started().Add(t.Duration) }

type workload struct {
	machine sched.Machine
	tasks   []task
	before  sched.History
	edge    sched.Bytes
	leftOut int
}

func workloadOf(r Report) (workload, error) {
	w := workload{machine: sched.Machine{CPUs: r.Cores, RAM: sched.Bytes(r.GB * float64(sched.GiB))}}
	if r.State != nil && r.State.Machine.RAM > 0 {
		w.machine.CPUs, w.machine.RAM = r.State.Machine.CPUs, r.State.Machine.RAM
	}
	for _, e := range entries(r) {
		if e.Submitted.IsZero() || e.unfinished && e.Stopped {
			w.leftOut++
			continue
		}
		name, _, _ := strings.Cut(e.Command, " ")
		w.tasks = append(w.tasks, task{entry: e, delegates: caller.External(name), after: -1})
	}
	if w.machine.RAM == 0 || w.machine.CPUs == 0 || !slices.ContainsFunc(w.tasks, func(t task) bool { return readMemory(t.Run) }) {
		return w, errors.New("the report does not hold what a replay needs: the size of the Mac, and commands with readings of free memory")
	}
	slices.SortStableFunc(w.tasks, func(a, b task) int { return a.Submitted.Compare(b.Submitted) })
	w.identify()
	w.chain()
	w.edge = w.machine.RAM / 16
	for _, t := range w.tasks {
		if t.Pressure == mac.PressureNormal && readMemory(t.Run) {
			w.edge = min(w.edge, t.LowestFree)
		}
	}
	return w, nil
}

// identify tells apart commands that share their first words. An estimate repeats the run times of the
// command's last runs to the nanosecond, so those runs are the ones in the log with the same durations.
func (w *workload) identify() {
	same, ran := make([]int, len(w.tasks)), map[time.Duration]int{}
	for i, t := range w.tasks {
		same[i] = i
		if !t.Stopped {
			ran[t.Duration] = i
		}
	}
	first := func(i int) int {
		for same[i] != i {
			i = same[i]
		}
		return i
	}
	known := make([]bool, len(w.tasks))
	for i, t := range w.tasks {
		for _, d := range t.Estimate.Times {
			if k, ok := ran[d]; ok && d > 0 && w.tasks[k].Command == t.Command {
				same[first(i)], known[i] = first(k), true
			}
		}
	}
	w.before = sched.NewHistory()
	for i := range w.tasks {
		t := &w.tasks[i]
		t.keys = sched.KeysOf(t.First, strconv.Itoa(first(i)), cmp.Or(t.Family, t.Command))
		if _, seeded := w.before.Records[t.keys.Command]; !known[i] && !seeded && t.Estimate.Times[0] > 0 {
			w.before.Records[t.keys.Command] = olderRuns(*t)
		}
	}
}

func olderRuns(t task) (r sched.Record) {
	for _, d := range t.Estimate.Times {
		if d > 0 {
			r.Runs = append(r.Runs, sched.Run{Peak: t.Estimate.Memory, Cores: t.Estimate.Cores, Duration: d, Clean: true})
		}
	}
	r.Peaks = []sched.Peak{{Bytes: t.Estimate.Most, At: t.Submitted}}
	return r
}

// chain links each command to the command of the same session that had ended last.
func (w *workload) chain() {
	var idle []int
	for i, t := range w.tasks {
		latest := -1
		for k, p := range idle {
			end := w.tasks[p].ended()
			if w.tasks[p].session() == t.session() && !end.After(t.Submitted) && (latest < 0 || end.After(w.tasks[idle[latest]].ended())) {
				latest = k
			}
		}
		if latest < 0 {
			idle = append(idle, i)
			continue
		}
		w.tasks[i].after, w.tasks[i].gap = idle[latest], t.Submitted.Sub(w.tasks[idle[latest]].ended())
		idle[latest] = i
	}
}

type shape struct {
	name string
	at   func(done float64) float64
}

// Logs of older versions hold only the peak of a run. These are two of the shapes in internal/sched/model_test.go.
var shapes = []shape{
	{"IF MEMORY GROWS EVENLY FOR HALF OF A RUN", func(done float64) float64 { return min(1, max(0.05, 2*done)) }},
	{"IF MEMORY JUMPS FROM 35% TO ITS PEAK NEAR THE END", func(done float64) float64 {
		return max(0.35*min(1, max(0.05, 5*done)), min(1, 0.35+13*(done-0.85)))
	}},
}

// Logs of older versions have no session, so each kind of agent counts as one.
func (t task) session() string { return cmp.Or(t.Session, t.Agent) }

func (t task) footprint(s shape, age time.Duration) sched.Bytes {
	if t.Stopped || age < 0 || age >= t.Duration {
		return 0
	}
	if len(t.Growth) > 0 {
		var held sched.Bytes
		for _, g := range t.Growth {
			if g.After <= age {
				held = g.Highest
			}
		}
		return held
	}
	return sched.Bytes(float64(t.Peak) * s.at(float64(age)/float64(t.Duration)))
}

// supply is the memory that commands could have had at a time of day, whoever else used the rest.
type supply []point

type point struct {
	at    time.Time
	bytes sched.Bytes
}

func (s supply) find(t time.Time) (int, bool) {
	return slices.BinarySearchFunc(s, t, func(p point, t time.Time) int { return p.at.Compare(t) })
}

func (s supply) at(t time.Time) sched.Bytes {
	i, found := s.find(t)
	switch {
	case len(s) == 0:
		return 0
	case i == len(s):
		return s[i-1].bytes
	case found || i == 0:
		return s[i].bytes
	}
	a, b := s[i-1], s[i]
	return a.bytes + sched.Bytes(float64(b.bytes-a.bytes)*float64(t.Sub(a.at))/float64(b.at.Sub(a.at)))
}

func (s *supply) set(p point) {
	i, found := s.find(p.at)
	if found {
		(*s)[i] = p
		return
	}
	*s = slices.Insert(*s, i, p)
}

func (w workload) supplyAtStarts(sh shape) (s supply) {
	for _, t := range w.tasks {
		if readMemory(t.Run) && t.Free >= w.edge {
			s.set(point{t.started(), t.Free + w.held(sh, t.started())})
		}
	}
	return s
}

// supply adds what the logged commands held to the free memory that they saw. Once macOS warns, free
// memory stops falling and only shows that demand had passed the edge. Such a reading can lower the
// supply but never raise it.
func (w workload) supply(sh shape) supply {
	s := w.supplyAtStarts(sh)
	var seen []task
	for _, t := range w.tasks {
		if readMemory(t.Run) {
			seen = append(seen, t)
		}
	}
	slices.SortStableFunc(seen, func(a, b task) int {
		return cmp.Or(cmp.Compare(a.Pressure, b.Pressure), cmp.Compare(a.Duration, b.Duration))
	})
	const close, tries = 256 * sched.MiB, 8
	for _, t := range seen {
		past := t.LowestFree < w.edge
		want := max(t.LowestFree, w.edge)
		for range tries {
			at, least := w.lowest(s, sh, t)
			if least <= want+close && (past || least >= want-close) {
				break
			}
			s.set(point{at, want + w.held(sh, at)})
		}
	}
	return s
}

func (w workload) held(sh shape, at time.Time) (sum sched.Bytes) {
	for _, t := range w.tasks {
		if t.Submitted.After(at) {
			break
		}
		sum += t.footprint(sh, at.Sub(t.started()))
	}
	return sum
}

func (w workload) lowest(s supply, sh shape, t task) (when time.Time, least sched.Bytes) {
	for at := t.started(); when.IsZero() || at.Before(t.ended()); at = at.Add(max(often, t.Duration/50)) {
		if free := s.at(at) - w.held(sh, at); when.IsZero() || free < least {
			when, least = at, free
		}
	}
	return when, least
}

// foresight is the share of pairs of a command that met a warning and one that did not for which the
// readings at starts alone predict less free memory for the first. A guess would reach half.
func (w workload) foresight(sh shape) (share float64, ok bool) {
	s := w.supplyAtStarts(sh)
	var warned, calm []sched.Bytes
	for _, t := range w.tasks {
		if !readMemory(t.Run) {
			continue
		}
		_, least := w.lowest(s, sh, t)
		if t.Pressure >= mac.PressureWarning {
			warned = append(warned, least)
		} else {
			calm = append(calm, least)
		}
	}
	for _, a := range warned {
		for _, b := range calm {
			share += float64(1-cmp.Compare(a, b)) / 2
		}
	}
	pairs := len(warned) * len(calm)
	return share / float64(max(1, pairs)), pairs > 0
}
