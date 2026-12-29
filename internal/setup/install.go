package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type installer struct {
	Config
	rec     *record
	changed bool
}

type step struct {
	name string
	run  func() error
}

// Install puts himem in place, or repairs and upgrades what is there. It says what it changes.
// It does not undo anything when a step fails: Install can continue from every state between two
// steps, and Uninstall can remove it. Agents hear of himem last, when it works.
func (c Config) Install() error {
	release, err := c.begin()
	if err != nil {
		return err
	}
	defer release()
	in := &installer{Config: c}
	steps := []step{{"~/.himem", in.files}, {"the shims", in.shims}, {"the launchd job", in.job}}
	files, skipped := c.agentFiles()
	for _, file := range files {
		steps = append(steps, step{c.short(file.path), func() error { return in.add(file) }})
	}
	done := "nothing"
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("%w. Install stopped at %s. Done before that: %s. `himem install` continues, and `himem uninstall` takes everything out", err, step.name, done)
		}
		done = strings.TrimPrefix(done+", "+step.name, "nothing, ")
	}
	for _, what := range skipped {
		c.say("Skipped %s.", what)
	}
	if !in.changed {
		c.say("himem is already installed. Nothing changed.")
		return nil
	}
	for _, p := range c.zshProbes() {
		if problem, cure := c.ask(p, c.managed()); problem != "" {
			c.say("Not working yet: %s. %s.", problem, cure)
		}
	}
	c.say("himem is installed. Agent sessions that are already running do not use it yet: restart them, or type /clear in Claude Code.")
	return nil
}

func (in *installer) did(format string, args ...any) {
	in.changed = true
	in.say(format, args...)
}

// files makes ~/.himem, or repairs it. The record comes before the binary, so that an older himem
// stops before it replaces a newer one.
func (in *installer) files() error {
	binary, err := os.ReadFile(in.Binary)
	if err != nil {
		return err
	}
	for _, own := range ownFolders {
		if err := in.make(own, ""); err != nil {
			return err
		}
	}
	if in.rec, err = in.loadRecord(); err != nil {
		return err
	}
	in.nameStrays(in.everywhere(in.rec))
	if exists(in.at(recordName)) {
		if err := in.make(own{recordName, 0o600}, ""); err != nil {
			return err
		}
	}
	if !exists(in.at("queue")) || !exists(in.at("daemon.lock")) || !exists(in.at("bell")) {
		if err := in.stop(); err != nil {
			return err
		}
	}
	if in.rec == nil {
		in.rec = &record{Version: recordVersion}
	}
	text := map[string]string{"bin/himem": string(binary), "path.zsh": pathZsh, "path": in.Path}
	for _, own := range ownFiles {
		if err := in.make(own, text[own.name]); err != nil {
			return err
		}
	}
	return nil
}

// stop ends a daemon that holds a queue, a bell or a lock that is gone. It comes before the new
// file, so that an install that stops in between still leaves the job for the next one to start.
func (in *installer) stop() error {
	on, err := in.loaded()
	if err != nil || !on {
		return err
	}
	if foreign, err := in.foreign(in.rec, on); err != nil || foreign {
		return err
	}
	return in.bootout()
}

// make stops at anything that himem did not make. The queue, the bell and the daemon's lock have
// no text and are only ever created: a daemon and its callers meet at the inode, so a new file
// would split them.
func (in *installer) make(own own, text string) error {
	path, mode := in.at(own.name), own.mode.Perm()
	info, err := os.Lstat(path)
	done := "Created %s"
	switch missing := errors.Is(err, fs.ErrNotExist); {
	case missing && own.mode.IsDir():
		err = os.Mkdir(path, mode)
	case missing && !own.mode.IsRegular():
		err = unix.Mkfifo(path, uint32(mode))
	case missing:
		err = swap(path, content{}, content{true, text}, mode)
	case err != nil:
	case info.Mode().Type() != own.mode.Type():
		err = notOurs(path)
	case info.Mode().Perm() != mode:
		done, err = "Corrected the mode of %s", os.Chmod(path, mode)
	default:
		done = ""
	}
	if err != nil {
		return err
	}
	if done != "" {
		in.did(done, in.short(path))
	}
	if text == "" {
		return nil
	}
	now, err := read(path)
	if err != nil || now.text == text {
		return err
	}
	if err := swap(path, now, content{true, text}, mode); err != nil {
		return err
	}
	in.did("Updated %s", in.short(path))
	return nil
}

func (in *installer) shims() error {
	var added, removed []string
	for _, tool := range in.Tools {
		path := in.at("bin", tool)
		_, wanted := in.find(tool)
		switch {
		case wanted == isShim(path):
		case !wanted:
			if err := os.Remove(path); err != nil {
				return err
			}
			removed = append(removed, tool)
		case exists(path):
			return notOurs(path)
		default:
			if err := os.Symlink("himem", path); err != nil {
				return err
			}
			added = append(added, tool)
		}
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
	file := target{in.plistPath(), "launchd"}
	on, err := in.loaded()
	if err != nil {
		return err
	}
	if foreign, err := in.foreign(in.rec, on); err != nil {
		return err
	} else if foreign {
		return fmt.Errorf("%s is a launchd job that himem did not make. If you do not need it, run `launchctl bootout %s` and move %s away",
			in.Label, in.service(), in.short(file.path))
	}
	change, err := in.plan(file)
	if err != nil {
		return err
	}
	if change == nil && in.rec.file(file.path) == nil {
		// It was there before this record, so uninstall must leave it.
		now, err := read(file.path)
		if err != nil {
			return err
		}
		change = &edit{now, now, entry{file.path, file.kind, true, []byte(now.text), []byte(now.text)}}
	}
	if change == nil && on {
		return nil
	}
	if on {
		if err := in.bootout(); err != nil {
			return err
		}
	}
	if err := in.apply(change); err != nil {
		return err
	}
	if err := in.bootstrap(); err != nil {
		return err
	}
	in.did("Registered %s with launchd, which starts it when a command needs it", in.Label)
	return nil
}

func (in *installer) add(file target) error {
	change, err := in.plan(file)
	if err != nil {
		return err
	}
	return in.apply(change)
}

// plan says what it leaves alone, and then there is no change to make.
func (in *installer) plan(file target) (*edit, error) {
	change, err := in.Config.plan(in.rec, file)
	if why := (leave{}); errors.As(err, &why) {
		in.say("Left %s alone: %s. %s, then run `himem install`.", in.short(file.path), why, why.cure)
		return nil, nil
	}
	return change, err
}

// apply goes by way of the file without any entry. The record changes in that moment, so a file
// never holds an entry that the record does not know, wherever this stops.
func (in *installer) apply(change *edit) error {
	if change == nil {
		return nil
	}
	path, mode := change.entry.Path, fs.FileMode(0o600)
	if change.entry.Kind == "launchd" {
		mode = 0o644
	}
	if err := swap(path, change.now, change.without, 0); err != nil {
		return err
	}
	var folders []string
	for dir := filepath.Dir(path); !exists(dir); dir = filepath.Dir(dir) {
		folders = append([]string{dir}, folders...)
	}
	in.rec.set(change.entry, folders)
	if err := in.save(); err != nil {
		return err
	}
	for _, dir := range folders {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
		in.did("Created %s", in.short(dir))
	}
	if err := swap(path, change.without, content{true, string(change.entry.After)}, mode); err != nil {
		return err
	}
	switch {
	case change.now.text == string(change.entry.After):
		in.did("Started a new %s", in.short(in.at(recordName)))
	case !change.now.exists:
		in.did("Created %s", in.short(path))
	case change.now != change.without:
		in.did("Updated himem in %s", in.short(path))
	default:
		in.did("Added himem to %s", in.short(path))
	}
	return nil
}

func (in *installer) save() error {
	path := in.at(recordName)
	now, err := read(path)
	if err != nil {
		return err
	}
	return swap(path, now, content{true, in.rec.encode()}, 0o600)
}
