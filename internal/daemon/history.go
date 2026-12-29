package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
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

type keys struct{ Command, Family, Folder string }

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
	return keys{class + command, class + "family/" + digest(prefix+caller.Family(argv)), folder}
}

// estimate takes the first run in a new folder for a command that has not run again since. A
// first build does more work than the next ones, so its record is not too low.
func (h history) estimate(k keys, m sched.Machine, now time.Time) (sched.Estimate, sched.Bytes) {
	record := func(key string) sched.Record {
		r := h.Records[key]
		if later, ok := strings.CutPrefix(key, "again/"); ok && len(r.Runs) == 0 {
			if first := h.Records["first/"+later]; len(first.Runs) > 0 {
				return first
			}
		}
		return r
	}
	cmd, family := record(k.Command), record(k.Family)
	return sched.Expect(m, cmd, family, now), cmd.Highest(m, now)
}

func (h history) learn(k keys, run sched.Run, m sched.Machine, now time.Time) {
	if run.Clean {
		h.Seen[k.Folder] = now
	}
	for _, key := range []string{k.Command, k.Family} {
		h.Records[key] = h.Records[key].Add(run, m, now)
	}
}
