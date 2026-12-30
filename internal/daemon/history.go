package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/caller"
	"github.com/Junnyyy/himem/internal/sched"
)

type history struct {
	Version int
	Records map[string]sched.Record
	Seen    map[string]time.Time
	Places  map[string]place `json:",omitempty"`
}

func loadHistory(path string) history {
	var h history
	if !readJSON(path, &h) || h.Version != 1 || h.Records == nil || h.Seen == nil {
		h = history{Version: 1, Records: make(map[string]sched.Record), Seen: make(map[string]time.Time)}
	}
	if h.Places == nil {
		h.Places = make(map[string]place)
	}
	h.prune(time.Now())
	return h
}

func readJSON(path string, v any) bool {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(f, 32<<20))
	return err == nil && json.Unmarshal(data, v) == nil
}

func replace(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".himem-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type keys struct {
	Command, Family, Folder string
	Server                  bool
}

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:16])
}

func (h history) identify(project int64, dir string, argv []string) keys {
	prefix := strconv.FormatInt(project, 16) + "\x00"
	command := digest(prefix + filepath.Base(argv[0]) + "\x00" + strings.Join(argv[1:], "\x00"))
	folder := digest(dir + "\x00" + command)
	class := "first/"
	if _, seen := h.Seen[folder]; seen {
		class = "again/"
	}
	family := caller.Family(argv)
	return keys{class + command, class + "family/" + digest(prefix+family), folder, caller.Serves(argv)}
}

// estimate uses the first run in a new folder until the command has run again. After that the first
// run still counts for its peak, because a repeat can also build everything.
func (h history) estimate(k keys, m sched.Machine, now time.Time) (sched.Estimate, sched.Bytes) {
	record := func(key string) sched.Record {
		r := h.Records[key]
		if later, ok := strings.CutPrefix(key, "again/"); ok {
			first := h.Records["first/"+later]
			if len(r.Runs) > 0 {
				return r.Raised(first, now)
			}
			if len(first.Runs) > 0 {
				return first.Raised(r, now)
			}
		}
		return r
	}
	cmd, family := record(k.Command), record(k.Family)
	return sched.Expect(m, cmd, family, now), cmd.Highest(m, now)
}

func (h history) learn(k keys, run sched.Run, m sched.Machine, now time.Time) {
	// A failed run counts as the first one here. It can have built everything.
	h.Seen[k.Folder] = now
	for _, key := range []string{k.Command, k.Family} {
		if run.Served && key == k.Family {
			continue // the next server may be another app, and many can start at once
		}
		if later, ok := strings.CutPrefix(key, "again/"); ok && !run.Clean && !run.Served && len(h.Records[key].Runs) == 0 {
			// The estimate still rests on the first run, so that is what a failure has to raise.
			if first := "first/" + later; len(h.Records[first].Runs) > 0 {
				key = first
			}
		}
		if r := h.Records[key].Add(run, m, now); len(r.Peaks) > 0 {
			h.Records[key] = r
		}
	}
	if max(len(h.Records), len(h.Seen)) > maxRecords*5/4 {
		h.prune(now)
	}
}

const (
	maxRecords  = 2000 // keeps the daemon under 20 MB, because it writes the file after each run
	forgetAfter = 30 * 24 * time.Hour
)

func (h history) prune(now time.Time) {
	forget(h.Seen, now, func(at time.Time) time.Time { return at })
	forget(h.Records, now, func(r sched.Record) (last time.Time) {
		for _, p := range r.Peaks { // every kept run leaves or renews one
			if p.At.After(last) {
				last = p.At
			}
		}
		return last
	})
}

// forget drops what is too old, and then the oldest above maxRecords.
func forget[V any](m map[string]V, now time.Time, used func(V) time.Time) {
	maps.DeleteFunc(m, func(_ string, v V) bool { return now.Sub(used(v)) > forgetAfter })
	if len(m) <= maxRecords {
		return
	}
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return used(m[a]).Compare(used(m[b])) })
	for _, key := range keys[:len(m)-maxRecords] {
		delete(m, key)
	}
}
