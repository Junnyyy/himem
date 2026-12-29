package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// read returns a person's file. A missing file is not an error, but a link to a missing file is.
func read(path string) (text string, exists bool, err error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Lstat(path); err == nil {
			return "", false, fmt.Errorf("%s is a link to a missing file", path)
		}
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	return string(data), true, err
}

// rewrite replaces the contents of a person's file in one step. It goes through a link and
// gives up if the file no longer holds old.
func rewrite(path, old, text string) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if err := unix.Access(target, unix.W_OK); err != nil {
		return fmt.Errorf("%s is read-only", path)
	}
	temp := filepath.Join(filepath.Dir(target), fmt.Sprintf(".himem-%d-%s", os.Getpid(), filepath.Base(target)))
	os.Remove(temp)
	defer os.Remove(temp)
	// A clone keeps the mode, the access list and the extended attributes.
	if err := unix.Clonefile(target, temp, 0); err != nil {
		info, err := os.Stat(target)
		if err != nil {
			return err
		}
		if err := write(temp, "", info.Mode().Perm()); err != nil {
			return err
		}
	}
	if err := write(temp, text, 0); err != nil {
		return err
	}
	if now, err := os.ReadFile(target); err != nil || string(now) != old {
		return fmt.Errorf("%s changed while himem was editing it, so run this again", path)
	}
	return os.Rename(temp, target)
}

// create makes a new file and fails if one appeared in the meantime.
func create(path, text string, mode fs.FileMode) error {
	temp := fmt.Sprintf("%s.himem-%d", path, os.Getpid())
	os.Remove(temp)
	defer os.Remove(temp)
	if err := write(temp, text, mode); err != nil {
		return err
	}
	return os.Link(temp, path)
}

// replace writes one of himem's own files by rename, so a running copy is never cut short.
func replace(path, text string, mode fs.FileMode) error {
	temp := fmt.Sprintf("%s.himem-%d", path, os.Getpid())
	os.Remove(temp)
	defer os.Remove(temp)
	if err := write(temp, text, mode); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

func write(path, text string, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Sync(), f.Close())
}
