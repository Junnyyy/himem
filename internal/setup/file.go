package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// content is what a path holds. The zero value is no file.
type content struct {
	exists bool
	text   string
}

// read returns a person's file. A missing file is not an error, but a link to a missing file is.
func read(path string) (content, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOTDIR) {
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

// swap takes a file from one content to another. Install, its rollback and uninstall change
// files only here, and only while a file holds what himem last saw in it. It writes through a
// link, by rename, so a running copy is never cut short. The mode is for a new file.
func swap(path string, from, to content, mode fs.FileMode) error {
	if from == to {
		return nil
	}
	if now, err := read(path); err == nil && now == to {
		return nil
	}
	target := path
	if from.exists {
		var err error
		if target, err = filepath.EvalSymlinks(path); err != nil {
			return err
		}
		if err := unix.Access(target, unix.W_OK); err != nil {
			return fmt.Errorf("%s is read-only", path)
		}
	}
	temp := fmt.Sprintf("%s.himem-%d", target, os.Getpid())
	os.Remove(temp)
	defer os.Remove(temp)
	if to.exists {
		if from.exists {
			info, err := os.Stat(target)
			if err != nil {
				return err
			}
			mode = info.Mode().Perm()
			// A clone keeps the access list and the extended attributes.
			_ = unix.Clonefile(target, temp, 0)
		}
		if err := write(temp, to.text, mode); err != nil {
			return err
		}
	}
	if now, err := read(path); err != nil || now != from {
		return fmt.Errorf("%s changed while himem was working, so himem left it as it is", path)
	}
	switch {
	case !from.exists:
		return os.Link(temp, path) // fails if a file has appeared
	case to.exists:
		return os.Rename(temp, target)
	}
	return os.Remove(path)
}

// write sets the mode whatever the umask is.
func write(path, text string, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
}
