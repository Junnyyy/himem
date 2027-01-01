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

type record struct {
	Version int
	Folders []string
	Files   []entry
	Sum     string
}

// JSON strings lose invalid UTF-8 bytes in dotfiles.
type entry struct {
	Path, Kind    string
	Existed       bool
	Before, After []byte
}

func (c Config) loadRecord() (*record, error) {
	path := c.at(recordName)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, notOurs(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &record{}
	_ = json.Unmarshal(data, r)
	if r.Version > recordVersion {
		return nil, fmt.Errorf("a newer himem wrote %s, and this older one cannot read it. Use the newer one", path)
	}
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

func (r *record) set(e entry, folders []string) {
	r.Files = append(slices.DeleteFunc(r.Files, func(old entry) bool { return old.Path == e.Path }), e)
	r.Folders = append(slices.DeleteFunc(r.Folders, func(old string) bool { return slices.Contains(folders, old) }), folders...)
}

func (r record) encode() string {
	encode := func() []byte {
		data, _ := json.MarshalIndent(r, "", "  ")
		return append(data, '\n')
	}
	r.Sum = ""
	r.Sum = fmt.Sprintf("%x", sha256.Sum256(encode()))
	return string(encode())
}
