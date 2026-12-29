package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// installer carries one run of Install and how to take it back.
type installer struct {
	Config
	rec     record
	undo    []func() error
	changed bool
}

// Install puts himem in place, or repairs and upgrades what is there. It says what it changes.
// If a step fails, the steps before it are undone.
func (c Config) Install() error {
	if err := c.check(); err != nil {
		return err
	}
	rec, err := c.loadRecord()
	if err != nil {
		return err
	}
	in := &installer{Config: c, rec: rec}
	for _, step := range []func() error{in.files, in.shims, in.job, in.claude, in.codex, in.zsh} {
		if err := step(); err != nil {
			if undoErr := in.rollback(); undoErr != nil {
				return fmt.Errorf("%w. Undoing the earlier steps failed too: %w", err, undoErr)
			}
			return fmt.Errorf("%w. Every change this run made was undone", err)
		}
	}
	if !in.changed {
		c.say("himem is already installed. Nothing changed.")
		return nil
	}
	c.say("himem is installed. Agent sessions that are already running do not use it yet: restart them, or type /clear in Claude Code.")
	return nil
}

func (in *installer) rollback() error {
	var errs []error
	for _, undo := range slices.Backward(in.undo) {
		errs = append(errs, undo())
	}
	return errors.Join(errs...)
}

func (in *installer) onUndo(f func() error) { in.undo = append(in.undo, f) }

func (in *installer) did(format string, args ...any) {
	in.changed = true
	in.say(format, args...)
}

// files makes ~/.himem. The queue, the bell and the daemon's lock are only ever created: a
// daemon and its callers meet at the inode, so a new file would split them.
func (in *installer) files() error {
	root := in.at()
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(root, 0o700); err != nil {
			return err
		}
		in.onUndo(func() error { return os.RemoveAll(root) })
		in.did("Created %s", in.short(root))
	}
	if err := in.private(root); err != nil {
		return err
	}
	file := func(path string) error { return create(path, "", 0o600) }
	folder := func(path string) error { return os.Mkdir(path, 0o700) }
	pipe := func(path string) error { return unix.Mkfifo(path, 0o600) }
	for _, own := range []struct {
		name string
		kind fs.FileMode
		make func(string) error
	}{
		{"queue", 0, file}, {"daemon.lock", 0, file}, {"bell", fs.ModeNamedPipe, pipe},
		{"run", fs.ModeDir, folder}, {"bin", fs.ModeDir, folder},
	} {
		path := in.at(own.name)
		info, err := os.Lstat(path)
		if err == nil {
			if info.Mode().Type() != own.kind {
				return fmt.Errorf("%s is not what himem made. Move it away and run this again", path)
			}
			continue
		}
		if err := own.make(path); err != nil {
			return err
		}
		in.onUndo(func() error { return os.Remove(path) })
		in.did("Created %s", in.short(path))
	}
	binary, err := os.ReadFile(in.Binary)
	if err != nil {
		return err
	}
	if err := in.put(in.at("bin", "himem"), string(binary), 0o755); err != nil {
		return err
	}
	return in.put(in.at("path.zsh"), pathZsh, 0o600)
}

func (in *installer) private(root string) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder. Move it away and run this again", root)
	}
	mode := info.Mode().Perm()
	if mode == 0o700 {
		return nil
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return err
	}
	in.onUndo(func() error { return os.Chmod(root, mode) })
	in.did("Made %s private", in.short(root))
	return nil
}

// put writes one of himem's own files, unless it is right already.
func (in *installer) put(path, text string, mode fs.FileMode) error {
	old, exists, err := read(path)
	if err != nil {
		return err
	}
	verb := "Created"
	if exists {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if old == text && info.Mode().Perm() == mode {
			return nil
		}
		verb = "Updated"
		in.onUndo(func() error { return replace(path, old, info.Mode().Perm()) })
	} else {
		in.onUndo(func() error { return removeIfThere(path) })
	}
	if err := replace(path, text, mode); err != nil {
		return err
	}
	if path != in.at("installed.json") {
		in.did("%s %s", verb, in.short(path))
	}
	return nil
}

func removeIfThere(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// shims links every managed tool this Mac has. A shim for a missing tool would make scripts
// believe the tool is there.
func (in *installer) shims() error {
	var added, removed []string
	for _, tool := range in.Tools {
		if _, ok := in.find(tool); !ok {
			continue
		}
		path := in.at("bin", tool)
		if isShim(path) {
			continue
		}
		if err := os.Symlink("himem", path); err != nil {
			return err
		}
		in.onUndo(func() error { return os.Remove(path) })
		added = append(added, tool)
	}
	entries, err := os.ReadDir(in.at("bin"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := in.at("bin", entry.Name())
		if _, ok := in.find(entry.Name()); !isShim(path) || ok && slices.Contains(in.Tools, entry.Name()) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		in.onUndo(func() error { return os.Symlink("himem", path) })
		removed = append(removed, entry.Name())
	}
	if len(added) > 0 {
		in.did("Added shims in %s for %s", in.short(in.at("bin")), strings.Join(added, ", "))
	}
	if len(removed) > 0 {
		in.did("Removed shims for tools that are not on PATH: %s", strings.Join(removed, ", "))
	}
	return nil
}

func isShim(path string) bool {
	target, err := os.Readlink(path)
	return err == nil && target == "himem"
}

func (in *installer) job() error {
	path, want := in.plistPath(), in.plist()
	if err := in.folders(filepath.Dir(path)); err != nil {
		return err
	}
	old, exists, err := read(path)
	if err != nil {
		return err
	}
	known := in.rec.file(path)
	if exists && old != want && !known.knows(old) {
		in.say("Left %s alone: %s.", in.short(path), "himem did not write what it holds")
	} else if old != want {
		if on, err := in.loaded(); err != nil {
			return err
		} else if on {
			in.onUndo(in.bootstrap)
			if err := in.bootout(); err != nil {
				return err
			}
		}
		file := edited{Path: path, Kind: "launchd", Created: true}
		if known != nil {
			file = *known
		}
		file.learn(version{want})
		if err := in.remember(file); err != nil {
			return err
		}
		if err := in.put(path, want, 0o644); err != nil {
			return err
		}
	}
	if on, err := in.loaded(); on || err != nil {
		return err
	}
	in.onUndo(in.bootout)
	if err := in.bootstrap(); err != nil {
		return err
	}
	in.did("Registered %s with launchd, which starts it when a command needs it", in.Label)
	return nil
}

// folders makes the missing part of a path that lies outside ~/.himem.
func (in *installer) folders(path string) error {
	if isDir(path) {
		return nil
	}
	if err := in.folders(filepath.Dir(path)); err != nil {
		return err
	}
	in.rec.Folders = append(in.rec.Folders, path)
	if err := in.save(); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		return err
	}
	in.onUndo(func() error { return os.Remove(path) })
	in.did("Created %s", in.short(path))
	return nil
}

func (in *installer) claude() error {
	if !isDir(in.ClaudeDir) {
		in.say("Skipped Claude Code: %s does not exist.", in.short(in.ClaudeDir))
		return nil
	}
	return in.edit(in.claudeFile())
}

func (in *installer) codex() error {
	if !isDir(in.CodexDir) {
		in.say("Skipped Codex: %s does not exist.", in.short(in.CodexDir))
		return nil
	}
	return in.edit(in.codexFile())
}

func (in *installer) zsh() error {
	if !in.usesZshLine() {
		in.say("Skipped the zsh files: neither Codex nor OpenCode is installed.")
		return nil
	}
	for _, path := range in.zshFiles() {
		if err := in.edit(path, "zsh"); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) claudeFile() (path, kind string) {
	return filepath.Join(c.ClaudeDir, "settings.json"), "claude"
}

func (c Config) codexFile() (path, kind string) {
	return filepath.Join(c.CodexDir, "AGENTS.md"), "codex"
}

var marks = map[string]mark{"claude": hooks{}, "codex": codexMark, "zsh": zshMark}

// edit puts himem's text into a person's file. The record is saved first, so that a crash
// between the two leaves nothing that uninstall does not know about.
func (in *installer) edit(path, kind string) error {
	mark := marks[kind]
	text, exists, err := read(path)
	if err != nil {
		return err
	}
	file := edited{Path: path, Kind: kind, Created: !exists}
	if known := in.rec.file(path); known != nil {
		file.Versions, file.Created = known.Versions, known.Created || !exists
	}
	if !exists {
		text = mark.blank()
	}
	after, added, err := mark.add(text, file.Versions)
	if why := leave(""); errors.As(err, &why) {
		in.say("Left %s alone: %s.", in.short(path), why)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if after == text {
		return nil
	}
	file.learn(added)
	if err := in.remember(file); err != nil {
		return err
	}
	if exists {
		err = rewrite(path, text, after)
	} else {
		err = create(path, after, 0o600)
	}
	if err != nil {
		return err
	}
	if exists {
		in.onUndo(func() error { return rewrite(path, after, text) })
		in.did("Added himem to %s", in.short(path))
	} else {
		in.onUndo(func() error { return os.Remove(path) })
		in.did("Created %s", in.short(path))
	}
	return nil
}

func (in *installer) remember(file edited) error {
	in.rec.set(file)
	return in.save()
}

func (in *installer) save() error {
	return in.put(in.at("installed.json"), in.rec.encode(), 0o600)
}
