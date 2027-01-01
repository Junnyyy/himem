package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/Junnyyy/himem/internal/words"
)

const (
	cloneACL = 4 // CLONE_ACL in sys/clonefile.h

	// From sys/unistd.h. For a folder, add a file to it and remove one from it.
	addOK    = 1 << 10 // _WRITE_OK
	deleteOK = 1 << 12 // _DELETE_OK
	removeOK = 1 << 14 // _RMFILE_OK
)

// content is what a path holds. The zero value is no file.
type content struct {
	exists bool
	text   string
}

// read returns a person's file. A missing file is not an error, but a link on the way to it that
// leads nowhere is, and so is a folder of the path that has become something else: the file may
// come back.
func read(path string) (content, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		for at := path; ; at = filepath.Dir(at) {
			if _, err := os.Lstat(at); err != nil {
				continue
			}
			if _, err := os.Stat(at); err != nil {
				return content{}, fmt.Errorf("%s is a link to something that is missing", at)
			}
			return content{}, nil
		}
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

func swap(path string, from, to content, mode fs.FileMode) error {
	if from == to {
		return nil
	}
	target, source := path, path
	var before fs.FileInfo
	if from.exists {
		var err error
		if target, err = filepath.EvalSymlinks(path); err != nil {
			return fileError(err)
		}
		if err := editable(target); err != nil {
			return fmt.Errorf("%s: %w", shownPath(path), err)
		}
		if to.exists {
			source = target
		}
		before, err = os.Lstat(source)
		if err != nil {
			return fileError(err)
		}
		if !before.Mode().IsRegular() {
			return changedFile(path)
		}
	}
	temp := fmt.Sprintf("%s.himem-%d", target, rand.Uint32())
	var staged fs.FileInfo
	ownsTemp := false
	defer func() {
		if ownsTemp {
			_ = os.Remove(temp)
		}
	}()
	if to.exists {
		create := os.O_EXCL | os.O_CREATE
		if from.exists {
			mode = before.Mode()
			// A clone keeps the access list and the extended attributes. It never replaces a file.
			if unix.Clonefile(target, temp, cloneACL) == nil {
				ownsTemp = true
				create = os.O_TRUNC
			}
		}
		f, err := os.OpenFile(temp, os.O_WRONLY|unix.O_NOFOLLOW|create, 0o600)
		if err != nil {
			return fileError(err)
		}
		ownsTemp = true
		_, err = f.WriteString(to.text)
		if err := errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
			return err
		}
		if from.exists {
			staged, err = os.Lstat(temp)
			if err != nil {
				return fileError(err)
			}
		}
	}
	if !holds(path, target, from) {
		return changedFile(path)
	}
	var err error
	switch {
	case !from.exists:
		err = unix.RenamexNp(temp, path, unix.RENAME_EXCL)
	case to.exists:
		err = unix.RenamexNp(temp, source, unix.RENAME_SWAP)
	default:
		err = unix.RenamexNp(source, temp, unix.RENAME_EXCL)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", shownPath(path), fileError(err))
	}
	ownsTemp = false
	if !from.exists {
		return nil
	}
	return finishSwap(path, source, temp, from, before, staged)
}

func finishSwap(path, source, temp string, from content, before, staged fs.FileInfo) error {
	displaced, err := os.Lstat(temp)
	if err == nil && os.SameFile(before, displaced) && displaced.Sys().(*syscall.Stat_t).Nlink == 1 &&
		(staged == nil || leadsTo(path, source)) && holds(temp, temp, from) {
		return fileError(os.Remove(temp))
	}

	kept := func(err error) error {
		message := fmt.Sprintf("%s changed while himem was working. Look for your last edit there or in %s", shownPath(path), shownPath(temp))
		if err != nil {
			return fmt.Errorf("%s: %w", message, fileError(err))
		}
		return errors.New(message)
	}
	if staged == nil {
		if err := unix.RenamexNp(temp, source, unix.RENAME_EXCL); err != nil {
			return kept(err)
		}
		return changedFile(path)
	}

	expected := staged
	for {
		live, err := os.Lstat(source)
		if err != nil || !os.SameFile(live, expected) {
			return kept(err)
		}
		if err := unix.RenamexNp(temp, source, unix.RENAME_SWAP); err != nil {
			return kept(err)
		}
		moved, err := os.Lstat(temp)
		if err != nil {
			return kept(err)
		}
		if os.SameFile(moved, staged) {
			return errors.Join(changedFile(path), fileError(os.Remove(temp)))
		}
		if os.SameFile(moved, expected) {
			return kept(nil)
		}
		expected, displaced = displaced, moved
	}
}

func fileError(err error) error {
	if err == nil || !words.Denial.MatchString(err.Error()) {
		return err
	}
	if e, ok := err.(*os.PathError); ok {
		return &os.PathError{Op: e.Op, Path: shownPath(e.Path), Err: fileError(e.Err)}
	}
	return errors.New("no access")
}

func shownPath(path string) string {
	if !words.Denial.MatchString(path) {
		return path
	}
	return words.Denial.ReplaceAllStringFunc(quote(path), func(phrase string) string {
		return strings.Join(strings.SplitN(phrase, "", 2), `'""'`)
	})
}

func changedFile(path string) error {
	return fmt.Errorf("%s changed while himem was working, so himem left it as it is", shownPath(path))
}

func leadsTo(path, target string) bool {
	now, err := filepath.EvalSymlinks(path)
	return err == nil && now == target
}

// holds reports whether path still leads to target, with that content.
func holds(path, target string, want content) bool {
	if want.exists && !leadsTo(path, target) {
		return false
	}
	now, err := read(target)
	return err == nil && now == want
}

// editable returns a leave for a file that himem could not change without harm, or not at all.
func editable(path string) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	write, replace, remove := unix.Access(path, unix.W_OK), unix.Access(path, deleteOK), unix.Access(dir, removeOK)
	switch {
	case int(st.Uid) != os.Getuid(): // an edit would make it the person's
		return leave{"it belongs to another user", "Put a file of your own in its place"}
	case st.Nlink > 1:
		return leave{"it has several hard links, and an edit would part them", "Replace it with a copy or a symbolic link"}
	case write != nil:
		return obstacle("it", path, write)
	case replace == nil:
		return roomIn(dir)
	case remove != nil:
		return obstacle("its folder", dir, remove)
	}
	return obstacle("it", path, replace)
}

// roomIn returns a leave for a folder in which himem cannot make a file. W_OK would also ask for
// the right to make folders, which himem does not need.
func roomIn(dir string) error {
	if err := unix.Access(dir, addOK); err != nil && isDir(dir) {
		return obstacle("its folder", dir, err)
	}
	return nil
}

// obstacle finds out why macOS answered no to a change of what is at path.
func obstacle(what, path string, no error) error {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return err
	}
	switch {
	case int(st.Uid) != os.Getuid():
		return leave{what + " belongs to another user", "Get the right to write there, or use a folder of your own"}
	case st.Flags&(unix.UF_IMMUTABLE|unix.UF_APPEND) != 0:
		return leave{what + " is locked", "Run `chflags nouchg,nouappnd " + quote(path) + "`"}
	case st.Mode&unix.S_IWUSR == 0:
		return leave{what + " is read-only", "Run `chmod u+w " + quote(path) + "`"}
	case no == unix.EROFS:
		return leave{what + " is on a volume that takes no changes", "Make that volume writable"}
	case no == unix.EPERM: // as in the sandbox of an agent
		return leave{what + " is closed to this process", "Run the same command in a terminal of your own"}
	}
	return leave{what + " has an access list that forbids the change", "Run `chmod -N " + quote(path) + "`, which removes the list"}
}

func (c Config) nameStrays(files []target) {
	for _, file := range files {
		paths := []string{file.path}
		if real, err := filepath.EvalSymlinks(file.path); err == nil && real != file.path {
			paths = append(paths, real)
		}
		for _, path := range paths {
			dir, name := filepath.Split(path)
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if e.Type().IsRegular() && temporary.MatchString(e.Name()) && temporary.ReplaceAllString(e.Name(), "") == name {
					c.say("%s looks like a copy of %s. Look for your last edit in this copy before you delete it.", c.short(dir+e.Name()), shownPath(name))
				}
			}
		}
	}
}
