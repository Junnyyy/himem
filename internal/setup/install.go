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
	before  content // the record's file when the run began
	saved   content // and as it is now
	fresh   bool    // this run made ~/.himem
	undo    []func() error
	changed bool
}

// Install puts himem in place, or repairs and upgrades what is there. It says what it changes.
// If a step fails, the steps before it are undone.
func (c Config) Install() error {
	release, err := c.begin()
	if err != nil {
		return err
	}
	defer release()
	in := &installer{Config: c}
	for _, step := range []func() error{in.files, in.shims, in.job, in.claude, in.codex, in.zsh} {
		if err := step(); err != nil {
			if left := in.rollback(); left != nil {
				return fmt.Errorf("%w. The other changes this run made were undone, but this was not: %w. `himem uninstall` still knows what himem put there", err, left)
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

// rollback returns what it had to leave. The record then stays, because it knows what that is.
func (in *installer) rollback() error {
	var left []error
	for _, undo := range slices.Backward(in.undo) {
		left = append(left, undo())
	}
	if err := errors.Join(left...); err != nil {
		return err
	}
	if in.fresh {
		return in.removeOwn()
	}
	return swap(in.at(recordName), in.saved, in.before, 0o600)
}

func (in *installer) onUndo(f func() error) { in.undo = append(in.undo, f) }

func (in *installer) did(format string, args ...any) {
	in.changed = true
	in.say(format, args...)
}

// files makes ~/.himem, or repairs it. The queue, the bell and the daemon's lock are only ever
// created: a daemon and its callers meet at the inode, so a new file would split them.
func (in *installer) files() error {
	if !exists(in.at()) {
		if err := os.Mkdir(in.at(), 0o700); err != nil {
			return err
		}
		in.fresh = true
		in.did("Created %s", in.short(in.at()))
	}
	for _, own := range layout {
		if err := in.checkOwn(own); err != nil {
			return err
		}
	}
	var err error
	if in.rec, in.before, err = in.loadRecord(); err != nil {
		return err
	}
	in.saved = in.before
	binary, err := os.ReadFile(in.Binary)
	if err != nil {
		return err
	}
	text := map[string]string{"bin/himem": string(binary), "path.zsh": pathZsh}
	for _, own := range layout {
		if err := in.makeOwn(own, text[own.name]); err != nil {
			return err
		}
	}
	return nil
}

// checkOwn corrects the mode of what is there, and stops at anything himem did not make.
func (in *installer) checkOwn(own own) error {
	path := in.at(own.name)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode().Type() != own.mode.Type() {
		return notOurs(path)
	}
	mode := info.Mode().Perm()
	if mode == own.mode.Perm() {
		return nil
	}
	if err := os.Chmod(path, own.mode.Perm()); err != nil {
		return err
	}
	in.onUndo(func() error { return os.Chmod(path, mode) })
	in.did("Corrected the mode of %s", in.short(path))
	return nil
}

func (in *installer) makeOwn(own own, text string) error {
	path := in.at(own.name)
	switch {
	case own.name == recordName:
		return nil // saved when there is something to record
	case text != "":
		return in.put(path, text, own.mode)
	case exists(path):
		return nil
	case own.mode.IsRegular():
		return in.put(path, "", own.mode)
	}
	mk := unix.Mkfifo
	if own.mode.IsDir() {
		mk = unix.Mkdir
	}
	if err := mk(path, uint32(own.mode.Perm())); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	in.onUndo(func() error {
		if own.mode.IsDir() {
			if _, err := in.sweep(own.name); err != nil {
				return err
			}
		}
		return os.Remove(path)
	})
	in.did("Created %s", in.short(path))
	return nil
}

// put gives one of himem's own files its text, unless it is right already.
func (in *installer) put(path, text string, mode fs.FileMode) error {
	from, err := read(path)
	to := content{exists: true, text: text}
	if err != nil || from == to {
		return err
	}
	verb := "Created"
	if from.exists {
		verb = "Updated"
	}
	return in.swap(path, from, to, mode, verb+" %s")
}

func (in *installer) swap(path string, from, to content, mode fs.FileMode, done string) error {
	if err := swap(path, from, to, mode); err != nil {
		return err
	}
	in.onUndo(func() error { return swap(path, to, from, mode) })
	in.did(done, in.short(path))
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
		if exists(path) {
			return notOurs(path)
		}
		if err := os.Symlink("himem", path); err != nil {
			return err
		}
		in.onUndo(func() error {
			if !isShim(path) {
				return fmt.Errorf("%s is not himem's any more", path)
			}
			return os.Remove(path)
		})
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

func (in *installer) job() error {
	path, want := in.plistPath(), in.plist()
	if err := in.folders(filepath.Dir(path)); err != nil {
		return err
	}
	old, err := read(path)
	if err != nil {
		return err
	}
	known := in.rec.file(path)
	if old.exists && old.text != want && !known.knows(old.text) {
		in.say("Left %s alone: %s.", in.short(path), "himem did not write what it holds")
	} else if old.text != want {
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
	from, err := read(path)
	if err != nil {
		return err
	}
	text := from.text
	if !from.exists {
		text = mark.blank()
	}
	file := edited{Path: path, Kind: kind, Created: !from.exists}
	if known := in.rec.file(path); known != nil {
		file.Versions, file.Created = known.Versions, known.Created || !from.exists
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
	done := "Created %s"
	if from.exists {
		done = "Added himem to %s"
	}
	return in.swap(path, from, content{exists: true, text: after}, 0o600, done)
}

func (in *installer) remember(file edited) error {
	in.rec.set(file)
	return in.save()
}

func (in *installer) save() error {
	now := content{exists: true, text: in.rec.encode()}
	if err := swap(in.at(recordName), in.saved, now, 0o600); err != nil {
		return err
	}
	in.saved = now
	return nil
}
