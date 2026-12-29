package setup

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
)

// record remembers what install did outside ~/.himem, so that uninstall can reverse exactly that.
type record struct {
	Folders []string // made by himem
	Files   []edited
}

type edited struct {
	Path     string
	Kind     string
	Created  bool      // himem made the file
	Versions []version // every one that himem put in, because a crash can leave either side of an upgrade
}

// version is the text that one edit put into a file, in order.
type version []string

func (e *edited) knows(text string) bool {
	return e != nil && slices.ContainsFunc(e.Versions, func(v version) bool { return slices.Equal(v, version{text}) })
}

func (e *edited) learn(added version) {
	if !slices.ContainsFunc(e.Versions, func(v version) bool { return slices.Equal(v, added) }) {
		e.Versions = append(slices.Clone(e.Versions), added)
	}
}

const recordName = "installed.json"

func (c Config) loadRecord() (record, error) {
	var r record
	if !isDir(c.at()) {
		return r, nil
	}
	data, err := os.ReadFile(c.at(recordName))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	// Damage here costs exactness, not safety: uninstall still knows its own lines by sight.
	if json.Unmarshal(data, &r) != nil {
		return record{}, nil
	}
	return r, nil
}

func (r *record) file(path string) *edited {
	i := slices.IndexFunc(r.Files, func(e edited) bool { return e.Path == path })
	if i < 0 {
		return nil
	}
	return &r.Files[i]
}

func (r *record) set(e edited) {
	if old := r.file(e.Path); old != nil {
		*old = e
		return
	}
	r.Files = append(r.Files, e)
}

func (r record) encode() string {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		panic(err) // plain strings always encode
	}
	return string(data) + "\n"
}
