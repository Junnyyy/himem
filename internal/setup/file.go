package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const (
	cloneACL = 4       // CLONE_ACL in sys/clonefile.h
	deleteOK = 1 << 12 // _DELETE_OK in sys/unistd.h
)

// content is what a path holds. The zero value is no file.
type content struct {
	exists bool
	text   string
}

// read returns a person's file. A missing file is not an error, but a link to a missing file is,
// and so is a folder of the path that has become something else: the file may come back.
func read(path string) (content, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(path); err == nil {
			return content{}, fmt.Errorf("%s is a link to a missing file", path)
		}
		return content{}, nil
	}
	if err != nil {
		return content{}, err
	}
	if !info.Mode().IsRegular() {
		return content{}, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	return content{exists: err == nil, text: string(data)}, err
}

// swap takes a file from one content to another, and only while it holds what himem last saw in
// it. It writes through a link, by rename, so a running copy is never cut short. The mode is for a
// new file.
func swap(path string, from, to content, mode fs.FileMode) error {
	if from == to {
		return nil
	}
	target := path
	if from.exists {
		var err error
		if target, err = filepath.EvalSymlinks(path); err != nil {
			return err
		}
		if err := editable(target); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	temp := fmt.Sprintf("%s.himem-%d", target, rand.Uint32())
	if to.exists {
		create := os.O_EXCL | os.O_CREATE
		if from.exists {
			info, err := os.Stat(target)
			if err != nil {
				return err
			}
			mode = info.Mode()
			// A clone keeps the access list and the extended attributes. It never replaces a file.
			if unix.Clonefile(target, temp, cloneACL) == nil {
				create = os.O_TRUNC
			}
		}
		f, err := os.OpenFile(temp, os.O_WRONLY|create, 0o600)
		if err != nil {
			return err
		}
		defer os.Remove(temp)
		_, err = f.WriteString(to.text)
		if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	if !holds(path, target, from) {
		return fmt.Errorf("%s changed while himem was working, so himem left it as it is", path)
	}
	switch {
	case !from.exists:
		if err := unix.RenamexNp(temp, path, unix.RENAME_EXCL); err != nil { // or a file has appeared
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	case to.exists:
		return os.Rename(temp, target)
	}
	return os.Remove(path)
}

// holds reports whether path still leads to target, with that content.
func holds(path, target string, want content) bool {
	if want.exists {
		if now, err := filepath.EvalSymlinks(path); err != nil || now != target {
			return false
		}
	}
	now, err := read(target)
	return err == nil && now == want
}

// editable returns a leave for a file that himem could not change without harm.
func editable(path string) error {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return err
	}
	if st.Nlink > 1 {
		return leave{"it has several hard links, and an edit would part them", "Replace it with a copy or a symbolic link"}
	}
	if unix.Access(path, unix.W_OK) != nil {
		return leave{"it is read-only", "Run `chmod u+w " + quote(path) + "`"}
	}
	if unix.Access(filepath.Dir(path), unix.W_OK) == nil && unix.Access(path, deleteOK) != nil {
		return leave{"its access list forbids to replace it", "Run `chmod -N " + quote(path) + "`, which removes the list"}
	}
	return nil
}
