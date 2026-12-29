package setup

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
)

const (
	recordName    = "installed.json"
	recordVersion = 1
)

// record is what install did outside ~/.himem, so that uninstall can take back exactly that.
type record struct {
	Version int
	Folders []string // made by himem
	Files   []entry
	Sum     string // of the rest. Uninstall writes these texts into a person's files, so damage must show.
}

// entry is one edited file. The texts are bytes, because JSON would change a file that is not UTF-8.
type entry struct {
	Path, Kind    string
	Existed       bool // before the edit
	Before, After []byte
}

// loadRecord returns nil when no record can be relied on.
func (c Config) loadRecord() (*record, error) {
	path := c.at(recordName)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, notOurs(path) // a new record would go through a link, into someone's file
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &record{}
	_ = json.Unmarshal(data, r) // the comparison below finds what is wrong
	if r.Version > recordVersion {
		return nil, fmt.Errorf("a newer himem wrote %s, and this older one cannot read it. Use the newer one", path)
	}
	// Every install has a launchd job.
	if r.encode() != string(data) || r.file(c.plistPath()) == nil {
		return nil, nil
	}
	return r, nil
}

func (r *record) file(path string) *entry {
	if r == nil {
		return nil
	}
	i := slices.IndexFunc(r.Files, func(e entry) bool { return e.Path == path })
	if i < 0 {
		return nil
	}
	return &r.Files[i]
}

// set puts e in the place of an older entry, with the folders that himem is about to make for it.
func (r *record) set(e entry, folders []string) {
	r.Files = append(slices.DeleteFunc(r.Files, func(old entry) bool { return old.Path == e.Path }), e)
	r.Folders = append(slices.DeleteFunc(r.Folders, func(old string) bool { return slices.Contains(folders, old) }), folders...)
}

func (r record) encode() string {
	encode := func() []byte {
		data, _ := json.MarshalIndent(r, "", "  ") // plain fields always encode
		return append(data, '\n')
	}
	r.Sum = ""
	r.Sum = fmt.Sprintf("%x", sha256.Sum256(encode()))
	return string(encode())
}
