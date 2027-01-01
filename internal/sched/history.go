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

func (h History) Estimate(k Keys, m Machine, now time.Time) (Estimate, Bytes) {
	cmd, family := h.withFirstRuns(k.Command, now), h.withFirstRuns(k.Family, now)
	return Expect(m, cmd, family, now), cmd.Highest(m, now)
}

func (h History) withFirstRuns(key string, now time.Time) Record {
	r := h.Records[key]
	first := h.Records[firstRuns(key)]
	if len(r.Runs) == 0 && len(first.Runs) > 0 {
		return first.Raised(r, now)
	}
	return r.Raised(first, now)
}

func firstRuns(key string) string {
	if later, ok := strings.CutPrefix(key, "again/"); ok {
		return "first/" + later
	}
	return key
}

func (h History) Learn(k Keys, run Run, m Machine, now time.Time) {
	h.Seen[k.Folder] = now
	taught := []string{k.Command}
	if !run.Served {
		taught = append(taught, k.Family)
	}
	for _, key := range taught {
		if failed := !run.Clean && !run.Served; failed && len(h.Records[key].Runs) == 0 {
			if first := firstRuns(key); len(h.Records[first].Runs) > 0 {
				key = first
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
