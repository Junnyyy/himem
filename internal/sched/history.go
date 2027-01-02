package sched

import (
	"maps"
	"slices"
	"strings"
	"time"
)

type History struct {
	Records map[string]Record
	Seen    map[string]time.Time
}

func NewHistory() History {
	return History{Records: map[string]Record{}, Seen: map[string]time.Time{}}
}

type Keys struct {
	Command, Family, Folder string
	Server                  bool
}

func KeysOf(first bool, command, family string) Keys {
	class := "again/"
	if first {
		class = "first/"
	}
	return Keys{Command: class + command, Family: class + "family/" + family}
}

func (k Keys) First() bool { return strings.HasPrefix(k.Command, "first/") }

func (h History) Estimate(k Keys, m Machine, now time.Time) Estimate {
	return Expect(m, h.record(k.Command, now), h.record(k.Family, now), now)
}

func (h History) record(key string, now time.Time) Record {
	r, other := h.Records[key], h.Records[otherRuns(key)]
	if strings.HasPrefix(key, "again/") && len(r.Runs) == 0 && len(other.Runs) > 0 {
		r, other = other, r
	}
	return r.Raised(other, now)
}

func otherRuns(key string) string {
	if later, ok := strings.CutPrefix(key, "again/"); ok {
		return "first/" + later
	}
	return "again/" + strings.TrimPrefix(key, "first/")
}

func (h History) Learn(k Keys, run Run, m Machine, now time.Time) {
	h.Seen[k.Folder] = now
	h.teach(k, run, m, now)
}

// Raise learns from a run whose end nobody saw. The folder may still need a full build, so its next run keeps
// the estimate of a first one.
func (h History) Raise(k Keys, run Run, m Machine, now time.Time) {
	run.Clean, run.Served = false, false
	h.teach(k, run, m, now)
}

func (h History) teach(k Keys, run Run, m Machine, now time.Time) {
	taught := []string{k.Command}
	if !run.Served {
		taught = append(taught, k.Family)
	}
	for _, key := range taught {
		if failed := !run.Clean && !run.Served; failed && len(h.Records[key].Runs) == 0 {
			if other := otherRuns(key); len(h.Records[other].Runs) > 0 {
				key = other
			}
		}
		if r := h.Records[key].Add(run, m, now); len(r.Peaks) > 0 {
			h.Records[key] = r
		}
	}
	if max(len(h.Records), len(h.Seen)) > MaxRecords*5/4 {
		h.Prune(now)
	}
}

const (
	MaxRecords  = 2000
	ForgetAfter = 30 * 24 * time.Hour
)

func (h History) Prune(now time.Time) {
	forget(h.Seen, now, func(at time.Time) time.Time { return at })
	forget(h.Records, now, func(r Record) (last time.Time) {
		for _, p := range r.Peaks {
			if p.At.After(last) {
				last = p.At
			}
		}
		return last
	})
}

func forget[V any](m map[string]V, now time.Time, used func(V) time.Time) {
	maps.DeleteFunc(m, func(_ string, v V) bool { return now.Sub(used(v)) > ForgetAfter })
	if len(m) <= MaxRecords {
		return
	}
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return used(m[a]).Compare(used(m[b])) })
	for _, key := range keys[:len(m)-MaxRecords] {
		delete(m, key)
	}
}
