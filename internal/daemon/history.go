package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return false
	}
	data, err := os.ReadFile(path)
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
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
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

func (h history) estimate(k keys, m sched.Machine, now time.Time) (sched.Estimate, sched.Bytes) {
	cmd, family := h.Records[k.Command], h.Records[k.Family]
	e := sched.Expect(m, cmd, family, now)
	// The policy package includes off-tree work in the lane's peak. The
	// initial scheduler only exposes the recorded tree peak.
	if r, ok := any(cmd).(interface {
		Highest(sched.Machine, time.Time) sched.Bytes
	}); ok {
		return e, r.Highest(m, now)
	}
	if len(cmd.Runs) == 0 || now.Sub(cmd.HighAt) > 30*24*time.Hour {
		return e, 0
	}
	return e, cmd.High
}

func (h history) learn(k keys, run sched.Run, m sched.Machine, now time.Time) {
	if run.Clean {
		h.Seen[k.Folder] = now
	}
	for _, key := range []string{k.Command, k.Family} {
		h.Records[key] = h.Records[key].Add(run, m, now)
	}
}
