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
	Path    string
	Kind    string
	Created bool     // himem made the file
	Added   []string // the text himem put in, in order
}

func (c Config) loadRecord() (record, error) {
	var r record
	if !isDir(c.at()) {
		return r, nil
	}
	data, err := os.ReadFile(c.at("installed.json"))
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
