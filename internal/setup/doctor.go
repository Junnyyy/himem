package setup

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const reinstall = "Run `himem install`"

type checkup struct {
	Config
	failed int
}

// Doctor checks an installation and prints one line per check. A failure says what to do.
func (c Config) Doctor() error {
	if err := c.check(); err != nil {
		return err
	}
	d := &checkup{Config: c}
	if _, err := os.Stat(c.at("bin", "himem")); err != nil {
		d.fail("himem is not installed", reinstall)
		return d.result()
	}
	d.files()
	tools := d.shims()
	d.job()
	d.claude(tools)
	d.codex()
	d.zsh(tools)
	return d.result()
}

func (d *checkup) result() error {
	switch d.failed {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("1 check failed")
	}
	return fmt.Errorf("%d checks failed", d.failed)
}

func (d *checkup) fail(what, action string) {
	d.failed++
	d.say("FAIL  %s. %s.", what, action)
}

func (d *checkup) report(ok bool, good, bad, action string) {
	if ok {
		d.say("ok    %s", good)
		return
	}
	d.fail(bad, action)
}

func (d *checkup) files() {
	before := d.failed
	for _, own := range []struct {
		name string
		mode fs.FileMode
	}{
		{".", fs.ModeDir | 0o700}, {"run", fs.ModeDir | 0o700}, {"bin", fs.ModeDir | 0o700},
		{"queue", 0o600}, {"daemon.lock", 0o600}, {"bell", fs.ModeNamedPipe | 0o600}, {"bin/himem", 0o755},
	} {
		name, want := own.name, own.mode
		info, err := os.Stat(d.at(name))
		if err != nil || info.Mode().Type() != want.Type() {
			d.fail(d.short(d.at(name))+" is missing or damaged", "Run `himem uninstall`, then `himem install`")
		} else if info.Mode().Perm() != want.Perm() {
			d.fail(d.short(d.at(name))+" has the wrong mode", fmt.Sprintf("Run `chmod %o '%s'`", want.Perm(), d.at(name)))
		}
	}
	if path, err := read(d.at("path.zsh")); err != nil || path.text != pathZsh {
		d.fail(d.short(d.at("path.zsh"))+" is missing or changed", reinstall)
	}
	if d.failed == before {
		d.say("ok    the files in %s are intact", d.short(d.at()))
	}
}

// shims returns the tools that should resolve to a shim.
func (d *checkup) shims() []string {
	var tools, missing []string
	for _, tool := range d.Tools {
		if _, ok := d.find(tool); !ok {
			continue
		}
		if isShim(d.at("bin", tool)) {
			tools = append(tools, tool)
		} else {
			missing = append(missing, tool)
		}
	}
	d.report(len(missing) == 0, fmt.Sprintf("%d tools have a shim", len(tools)),
		"no shim for "+strings.Join(missing, ", "), reinstall)
	return tools
}

func (d *checkup) job() {
	plist, err := read(d.plistPath())
	if err != nil || plist.text != d.plist() {
		d.fail(d.short(d.plistPath())+" is missing or changed", "Delete it if it exists, then run `himem install`")
	}
	on, err := d.loaded()
	if err != nil {
		d.fail(err.Error(), "Log in to this Mac's desktop and run `himem doctor` in a terminal there")
		return
	}
	d.report(on, "launchd knows "+d.Label, "launchd does not know "+d.Label,
		"Allow himem in System Settings > General > Login Items & Extensions, then run `himem install`")
}

func (d *checkup) entry(path, kind string) {
	now, err := read(path)
	if err != nil {
		d.fail(err.Error(), "Correct that, then run `himem install`")
		return
	}
	text := now.text
	if text == "" {
		text = d.mark(kind).blank()
	}
	after, _, err := d.mark(kind).add(text, nil)
	name := d.short(path)
	if err != nil {
		d.fail(fmt.Sprintf("himem has no working entry in %s: %v", name, err), "Correct the file, then run `himem install`")
		return
	}
	d.report(after == text, name+" has himem's entry", name+" lacks himem's entry", reinstall)
}

func (d *checkup) claude(tools []string) {
	if !isDir(d.ClaudeDir) {
		return
	}
	d.entry(d.claudeFile())
	path, _ := d.claudeFile()
	if now, err := read(path); err == nil {
		if settings, ok := decode(now.text).(map[string]any); ok && settings["disableAllHooks"] == true {
			d.fail(d.short(path)+" turns all hooks off, himem's included", "Remove disableAllHooks from it")
		}
	}
	d.resolve("a Claude Code command", "Look for a line in ~/.zshenv that changes PATH", tools,
		[]string{"CLAUDECODE=1"}, "-c", d.envLine()+"\n")
}

func (d *checkup) codex() {
	if !isDir(d.CodexDir) {
		return
	}
	d.entry(d.codexFile())
	other := filepath.Join(d.CodexDir, "AGENTS.override.md")
	if now, err := read(other); err == nil && strings.TrimSpace(now.text) != "" && !codexMark.has(now.text) {
		d.fail("Codex reads "+d.short(other)+" in place of AGENTS.md", "Copy the himem block into it")
	}
}

func (d *checkup) zsh(tools []string) {
	if !d.usesZshLine() {
		return
	}
	files := d.zshFiles()
	for _, path := range files {
		d.entry(path, "zsh")
	}
	agent := []string{"CODEX_THREAD_ID=doctor"}
	last := "Make the himem line the last one in "
	d.resolve("a Codex command (zsh -c)", last+d.short(files[len(files)-2]), tools, agent, "-c", "")
	d.resolve("a Codex login command (zsh -lc)", last+d.short(files[len(files)-1]), tools, agent, "-lc", "")
}

// resolve asks a real shell where it finds each tool. Another folder may come before the shims,
// as Claude Code's own does, so only the answer counts and not the order of PATH.
func (d *checkup) resolve(who, action string, tools, env []string, flag, prelude string) {
	const say = `print; for tool; do print -r -- "himem-doctor:$tool:$(whence -p -- $tool)"; done`
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/zsh", append([]string{flag, prelude + say, "zsh"}, tools...)...)
	path := slices.DeleteFunc(filepath.SplitList(d.Path), func(dir string) bool { return dir == d.at("bin") })
	cmd.Env = append([]string{"HOME=" + d.Home, "PATH=" + strings.Join(path, ":"), "TERM=dumb"}, env...)
	if d.ZshDir != d.Home {
		cmd.Env = append(cmd.Env, "ZDOTDIR="+d.ZshDir)
	}
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()

	found := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if rest, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "himem-doctor:"); ok {
			tool, path, _ := strings.Cut(rest, ":")
			found[tool] = path
		}
	}
	var missed []string
	for _, tool := range tools {
		if path, ok := found[tool]; !ok {
			d.fail("no answer from the shell for "+who, "Check that zsh starts without an error")
			return
		} else if path != d.at("bin", tool) {
			missed = append(missed, tool+" ("+path+")")
		}
	}
	d.report(len(missed) == 0, who+" finds the shims", who+" misses the shim for "+strings.Join(missed, ", "), action)
}
