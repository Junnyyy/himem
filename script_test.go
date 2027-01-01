package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Junnyyy/himem/internal/words"
)

type github struct {
	latest   string
	himem    []byte
	sum      string
	requests []string
	address  string
}

func serve(t *testing.T, tag string) *github {
	g := &github{latest: tag}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.requests = append(g.requests, r.URL.Path)
		const releases = "/Junnyyy/himem/releases"
		name := "himem_" + g.latest + "_darwin_arm64.tar.gz"
		switch r.URL.Path {
		case releases + "/latest":
			to := releases
			if g.released() {
				to += "/tag/" + g.latest
			}
			http.Redirect(w, r, "https://github.com"+to, http.StatusFound)
		case releases, releases + "/tag/" + g.latest:
		case releases + "/download/" + g.latest + "/" + name:
			w.Write(g.himem)
		case releases + "/download/" + g.latest + "/checksums.txt":
			fmt.Fprintf(w, "%064d  himem\n%s  %s\n", 0, g.sum, name)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	g.address = server.Listener.Addr().String()
	return g
}

func (g *github) publish(t *testing.T, himem []byte) {
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	files := tar.NewWriter(zipped)
	header := files.WriteHeader(&tar.Header{Name: "himem", Mode: 0o755, Size: int64(len(himem))})
	_, wrote := files.Write(himem)
	if err := errors.Join(header, wrote, files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	g.himem, g.sum = archive.Bytes(), fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
}

func (g *github) released() bool { return g.latest != "" }

func (g *github) downloads() (paths []string) {
	for _, path := range g.requests {
		if strings.Contains(path, "/download/") {
			paths = append(paths, path)
		}
	}
	return paths
}

type person struct {
	t                      *testing.T
	home, tools, stand     string
	temporary, environment []string
}

func newPerson(t *testing.T, g *github) *person {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := &person{t: t, home: root + "/home", tools: root + "/tools", stand: root + "/stand"}
	p.write(p.tools+"/curl", "#!/bin/sh\nexec /usr/bin/curl --insecure --connect-to ::"+g.address+" \"$@\"\n")
	p.write(p.tools+"/mktemp", "#!/bin/sh\nmade=$(/usr/bin/mktemp \"$@\") || exit\necho \"$made\" >>'"+root+"/made'\necho \"$made\"\n")
	if err := os.MkdirAll(p.home, 0o755); err != nil {
		t.Fatal(err)
	}
	p.environment = []string{"HOME=" + p.home, "PATH=" + p.tools + ":" + systemPATH, "TERM=xterm-256color"}
	return p
}

const systemPATH = "/usr/bin:/bin:/usr/sbin:/sbin"

func (p *person) write(path, text string) {
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o755)); err != nil {
		p.t.Fatal(err)
	}
}

func (p *person) read(path string) string {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.t.Fatal(err)
	}
	return string(data)
}

type ran struct {
	stdout, stderr string
	exit           int
}

func (p *person) pipeInto(shell, script string) ran {
	cmd := exec.Command(shell)
	cmd.Stdin = strings.NewReader(script)
	return p.finish(cmd)
}

func (p *person) finish(cmd *exec.Cmd) ran {
	var stdout, stderr bytes.Buffer
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = p.environment, p.home, &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		p.t.Fatal(err)
	}
	r := ran{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
	if found := words.Denial.FindString(r.stdout + r.stderr); found != "" {
		p.t.Errorf("Codex would take %q for a denial:\n%s%s", found, r.stdout, r.stderr)
	}
	p.temporary = strings.FieldsFunc(p.read(filepath.Dir(p.home)+"/made"), func(r rune) bool { return r == '\n' })
	for _, dir := range p.temporary {
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
			p.t.Errorf("%s is left", dir)
		}
	}
	return r
}

func (p *person) standIn() string {
	p.reply("install", `Created ~/.himem
Created ~/.himem/bin/himem
Added shims in ~/.himem/bin for make, swift
Added himem to ~/.claude/settings.json
Added himem to ~/.zshenv
Registered dev.himem with launchd, which starts it when a command needs it
Skipped ~/.codex/AGENTS.md: there is no such folder
A line that this script has never seen
Left ~/.zlogin alone: it is read-only. Run chmod, then run `+"`SELF install`"+`.
Not working yet: a Codex command misses the shims. Make the himem line the last one.
himem is installed. Agent sessions that are already running do not use it yet: restart them, or type /clear in Claude Code.
`, 0)
	p.reply("doctor", `ok    the files in ~/.himem are intact
ok    2 tools have a shim
skip  what a shell finds, until these files are right
ok    a Claude Code command finds the shims
`, 0)
	return `#!/bin/sh
stand='` + p.stand + `'
self=$(cd "$(dirname "$0")" && pwd -P)/himem
echo "$self $1" >>"$stand/calls"
case $1 in
version)
	[ -f "$stand/version" ] || { echo 'himem: unknown command "version". Run himem help' >&2; exit 1; }
	cat "$stand/version"
	exit
	;;
install)
	[ ! -f "$stand/interrupt" ] || kill -TERM 0
	if [ "$(cat "$stand/install.exit")" = 0 ] && ! [ "$self" -ef "$HOME/.himem/bin/himem" ]; then
		mkdir -p "$HOME/.himem/bin" && cp "$self" "$HOME/.himem/bin/himem"
	fi
	;;
esac
sed "s|SELF|$self|g" "$stand/$1"
[ ! -f "$stand/$1.err" ] || sed "s|SELF|$self|g" "$stand/$1.err" >&2
exit "$(cat "$stand/$1.exit")"
`
}

func (p *person) reply(command, out string, exit int) {
	p.write(p.stand+"/"+command, out)
	p.write(p.stand+"/"+command+".exit", fmt.Sprint(exit))
}

func (p *person) complain(command, text string) { p.write(p.stand+"/"+command+".err", text) }

func (p *person) calls() (calls []string) {
	for line := range strings.Lines(p.read(p.stand + "/calls")) {
		line = strings.TrimSpace(line)
		space := strings.LastIndexByte(line, ' ')
		path, command := line[:space], line[space+1:]
		switch {
		case path == p.home+"/.himem/bin/himem":
			calls = append(calls, "installed "+command)
		case strings.HasPrefix(path, "/private/tmp/himem."):
			calls = append(calls, "downloaded "+command)
		default:
			calls = append(calls, path+" "+command)
		}
	}
	return calls
}

func scripted(t *testing.T) (*github, *person, string) {
	g := serve(t, "v0.2.0")
	p := newPerson(t, g)
	g.publish(t, []byte(p.standIn()))
	return g, p, installScript(t)
}

func installScript(t *testing.T) string {
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	return string(script)
}

func (p *person) installOld(himem, version string) {
	p.write(p.home+"/.himem/bin/himem", himem)
	if version != "" {
		p.write(p.stand+"/version", version+"\n")
	}
}

func says(t *testing.T, got string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(got, line) {
			t.Errorf("no %q in\n%s", line, got)
		}
	}
}

func TestScriptInstallsOnAMacWithoutHimem(t *testing.T) {
	t.Parallel()
	const want = `
  himem  Installing v0.2.0

  Download
  ok    himem v0.2.0, and its checksum matches

  Set up
  ok    Created ~/.himem/bin/himem
  ok    Added shims in ~/.himem/bin for make, swift
  ok    Added himem to ~/.claude/settings.json
  ok    Added himem to ~/.zshenv
  ok    Registered dev.himem with launchd, which starts it when a command needs it
  skip  ~/.codex/AGENTS.md: there is no such folder
  ok    A line that this script has never seen

  Check
  ok    The files in ~/.himem are intact
  ok    2 tools have a shim
  skip  what a shell finds, until these files are right
  ok    A Claude Code command finds the shims

  Ready  Start a new agent session. Its builds go through himem.

  ~/.himem/bin/himem top        watch what runs and what waits
  ~/.himem/bin/himem uninstall  take it all out again

`
	for _, shell := range []string{"/bin/bash", "/bin/sh", "/bin/dash"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			_, p, script := scripted(t)
			r := p.pipeInto(shell, script)
			if r.exit != 0 || r.stdout != want || r.stderr != "" {
				t.Errorf("exit %d\n%s%s", r.exit, r.stdout, r.stderr)
			}
			if want := []string{"downloaded install", "installed doctor"}; !slices.Equal(p.calls(), want) {
				t.Errorf("calls %q, want %q", p.calls(), want)
			}
			if len(p.temporary) != 1 {
				t.Errorf("temporary folders %q", p.temporary)
			}
		})
	}
}

func TestScriptUpdatesAnotherHimem(t *testing.T) {
	t.Parallel()
	for version, title := range map[string]string{
		"v0.1.0": "Updating v0.1.0 to v0.2.0",
		"":       "Updating to v0.2.0",
	} {
		t.Run(title, func(t *testing.T) {
			_, p, script := scripted(t)
			p.installOld(p.standIn(), version)
			p.reply("install", "Updated ~/.himem/bin/himem\nCreated ~/.himem/bell\nhimem is installed.\n", 0)
			r := p.pipeInto("/bin/bash", script)
			if r.exit != 0 {
				t.Fatalf("exit %d\n%s%s", r.exit, r.stdout, r.stderr)
			}
			says(t, r.stdout, "  himem  "+title+"\n",
				"  Set up\n  ok    Updated ~/.himem/bin/himem\n  ok    Created ~/.himem/bell\n\n", "  Ready  Start new agent sessions to use v0.2.0. If the old himem is running, it stops once it has been idle for 5 minutes.")
			if want := []string{"installed version", "downloaded install", "installed doctor"}; !slices.Equal(p.calls(), want) {
				t.Errorf("calls %q, want %q", p.calls(), want)
			}
		})
	}
}

func TestScriptChecksTheLatestHimemWithoutADownload(t *testing.T) {
	t.Parallel()
	g, p, script := scripted(t)
	p.installOld(p.standIn(), "v0.2.0")
	p.reply("install", "himem is already installed. Nothing changed.\n", 0)
	r := p.pipeInto("/bin/bash", script)
	if r.exit != 0 {
		t.Fatalf("exit %d\n%s%s", r.exit, r.stdout, r.stderr)
	}
	says(t, r.stdout, "  himem  v0.2.0 is the latest version\n\n  Set up\n  ok    Nothing changed\n\n  Check\n",
		"  Ready  You have the latest himem.\n")
	if strings.Contains(r.stdout, "uninstall") {
		t.Errorf("it lists commands again:\n%s", r.stdout)
	}
	if got := g.downloads(); len(got) > 0 {
		t.Errorf("it downloaded %q", got)
	}
	if want := []string{"installed version", "installed install", "installed doctor"}; !slices.Equal(p.calls(), want) {
		t.Errorf("calls %q, want %q", p.calls(), want)
	}
}

func TestScriptRunsNothingWithAWrongChecksum(t *testing.T) {
	t.Parallel()
	g, p, script := scripted(t)
	g.sum = strings.Repeat("0", 64)
	r := p.pipeInto("/bin/bash", script)
	says(t, r.stderr, "  Stopped  The checksum of himem v0.2.0 does not match", "Nothing was changed.")
	if r.exit != 1 || len(p.calls()) > 0 {
		t.Errorf("exit %d, calls %q", r.exit, p.calls())
	}
	if _, err := os.Lstat(p.home + "/.himem"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("~/.himem: %v", err)
	}
}

func TestScriptShowsTheCureOfDoctor(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, doctor, stderr, closing string
		exit                          int
		rows                          []string
	}{
		{"one", "ok    2 tools have a shim\nFAIL  no shim for make. Run `himem install`.\n", "himem: failed checks: 1\n",
			"  Not ready  Do what the FAIL line says, then check again:", 1,
			[]string{"  FAIL  no shim for make. Run `himem install`.\n"}},
		{"two", "FAIL  a. Do b.\nFAIL  c. Do d.\n", "himem: failed checks: 2\n",
			"  Not ready  Do what the FAIL lines say, then check again:", 1,
			[]string{"  FAIL  a. Do b.\n  FAIL  c. Do d.\n"}},
		{"an unknown line", "ok    2 tools have a shim\nwhat is this\n", "",
			"  Not ready  Do what the FAIL line says", 0, []string{"  FAIL  what is this\n"}},
		{"a crash", "ok    2 tools have a shim\n", "a notice of macOS\npanic: oh\n",
			"  Not ready  Do what the FAIL line says", 2, []string{"  FAIL  doctor stopped before it finished, with exit status 2. panic: oh\n"}},
		{"no line", "", "", "  Not ready  Do what the FAIL line says", 0, []string{"  FAIL  doctor stopped before it finished"}},
		{"ended early", "ok    a Claude Code command finds the shims\n", "",
			"  Not ready  Do what the FAIL line says", 137, []string{"  FAIL  doctor stopped before it finished, with exit status 137."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, p, script := scripted(t)
			p.reply("doctor", c.doctor, c.exit)
			p.complain("doctor", c.stderr)
			r := p.pipeInto("/bin/bash", script)
			if r.exit != 1 {
				t.Errorf("exit %d", r.exit)
			}
			says(t, r.stdout, append(c.rows, c.closing, "then check again:\n\n  ~/.himem/bin/himem doctor\n")...)
			if strings.Contains(r.stdout, "failed checks") || strings.Contains(r.stdout, "  Ready") {
				t.Error(r.stdout)
			}
		})
	}
}

func TestScriptDoesNotCallAMacWithoutAnAgentReady(t *testing.T) {
	t.Parallel()
	_, p, script := scripted(t)
	p.reply("doctor", "ok    the files in ~/.himem are intact\nok    2 tools have a shim\n", 0)
	r := p.pipeInto("/bin/bash", script)
	says(t, r.stdout, "  Installed  himem found no agent on this Mac. Install Claude Code, Codex, or OpenCode, then run this again.\n")
	if r.exit != 0 || strings.Contains(r.stdout, "  Ready") {
		t.Errorf("exit %d\n%s", r.exit, r.stdout)
	}
}

func TestScriptShowsWhyInstallFailedWithAPathThatStays(t *testing.T) {
	t.Parallel()
	_, p, script := scripted(t)
	p.reply("install", "Created ~/.himem\n", 1)
	p.complain("install", "himem: no room. Install stopped at the shims. `SELF install` continues, and `SELF uninstall` takes everything out\n")
	p.installOld(p.standIn(), "v0.1.0")
	p.reply("install", "Created ~/.himem\n", 1)
	r := p.pipeInto("/bin/bash", script)
	says(t, r.stdout,
		"  ok    Created ~/.himem\n",
		"  FAIL  himem: no room. Install stopped at the shims. `~/.himem/bin/himem install` continues, and `~/.himem/bin/himem uninstall` takes everything out\n",
		"  Not ready  Correct that, then run the same command again.\n")
	if r.exit != 1 || strings.Contains(r.stdout+r.stderr, "/tmp/himem.") {
		t.Errorf("exit %d\n%s%s", r.exit, r.stdout, r.stderr)
	}
	if want := []string{"installed version", "downloaded install"}; !slices.Equal(p.calls(), want) {
		t.Errorf("calls %q, want %q", p.calls(), want)
	}
}

func TestScriptDoesNotAdviseAHimemThatIsNotThere(t *testing.T) {
	t.Parallel()
	_, p, script := scripted(t)
	p.reply("install", "", 1)
	p.complain("install", "himem: ~/.himem/bin/himem is not what himem made. Install stopped at ~/.himem. Done before that: nothing. `SELF install` continues, and `SELF uninstall` takes everything out\n")
	r := p.pipeInto("/bin/bash", script)
	says(t, r.stdout, "Done before that: nothing.\n", "  Not ready  Correct that, then run the same command again.\n")
	if r.exit != 1 || strings.Contains(r.stdout, "continues") {
		t.Errorf("exit %d\n%s", r.exit, r.stdout)
	}
}

func TestScriptIgnoresWhatOthersPrintOnStderr(t *testing.T) {
	t.Parallel()
	_, p, script := scripted(t)
	for _, command := range []string{"install", "doctor"} {
		p.complain(command, "himem(811) MallocStackLogging: a notice of macOS\n")
	}
	r := p.pipeInto("/bin/bash", script)
	says(t, r.stdout, "  Ready  Start a new agent session.")
	if r.exit != 0 || strings.Contains(r.stdout, "MallocStackLogging") {
		t.Errorf("exit %d\n%s", r.exit, r.stdout)
	}
}

func TestScriptStopsAtALink(t *testing.T) {
	t.Parallel()
	for _, link := range []string{"/.himem", "/.himem/bin", "/.himem/bin/himem"} {
		t.Run(link, func(t *testing.T) {
			_, p, script := scripted(t)
			p.installOld(p.standIn(), "v0.2.0")
			elsewhere := filepath.Dir(p.home) + "/elsewhere"
			if err := errors.Join(os.Rename(p.home+link, elsewhere), os.Symlink(elsewhere, p.home+link)); err != nil {
				t.Fatal(err)
			}
			r := p.pipeInto("/bin/bash", script)
			says(t, r.stderr, "  Stopped  "+p.home+link+" is a link", "Nothing was changed.")
			if r.exit != 1 || len(p.calls()) > 0 {
				t.Errorf("exit %d, calls %q", r.exit, p.calls())
			}
		})
	}
}

func TestScriptRemovesItsFolderWhenItIsToldToEnd(t *testing.T) {
	t.Parallel()
	_, p, script := scripted(t)
	p.write(p.stand+"/interrupt", "")
	r := p.pipeInto("/bin/bash", script)
	if r.exit == 0 || len(p.temporary) != 1 {
		t.Errorf("exit %d, temporary folders %q\n%s", r.exit, p.temporary, r.stdout)
	}
}

func TestScriptSaysWhyItCannotBegin(t *testing.T) {
	// A parallel TLS server could take the port that "no GitHub" closes.
	t.Run("no release", func(t *testing.T) {
		g, p, script := scripted(t)
		g.latest = ""
		r := p.pipeInto("/bin/bash", script)
		says(t, r.stderr, "  Stopped  himem has no release yet.", "Nothing was changed.")
		if r.exit != 1 || r.stdout != "" {
			t.Errorf("exit %d\n%s", r.exit, r.stdout)
		}
	})
	t.Run("no GitHub", func(t *testing.T) {
		closed := httptest.NewServer(nil)
		closed.Close()
		p := newPerson(t, &github{address: closed.Listener.Addr().String()})
		r := p.pipeInto("/bin/bash", installScript(t))
		says(t, r.stderr, "  Stopped  Could not find the latest himem on GitHub.", "Nothing was changed.")
		if r.exit != 1 || r.stdout != "" {
			t.Errorf("exit %d\n%s", r.exit, r.stdout)
		}
	})
}

func TestScriptThatIsCutOffDoesNothing(t *testing.T) {
	t.Parallel()
	g, p, script := scripted(t)
	lines := strings.SplitAfter(strings.TrimSuffix(script, "\n"), "\n")
	for _, part := range []string{strings.Join(lines[:len(lines)-1], ""), script[:len(script)/2]} {
		r := p.pipeInto("/bin/bash", part)
		if r.stdout != "" || len(g.requests) > 0 || len(p.calls()) > 0 || len(p.temporary) > 0 {
			t.Errorf("requests %q, calls %q\n%s", g.requests, p.calls(), r.stdout)
		}
	}
}

func TestScriptColoursATerminal(t *testing.T) {
	t.Parallel()
	_, p, script := scripted(t)
	p.write(p.stand+"/install.sh", script)
	p.reply("doctor", "ok    2 tools have a shim\nskip  the rest\nFAIL  no shim for make. Run `himem install`.\nFAIL  ~/.zlogin is read-only. Run `chmod u+w '/Users/a  b/.zlogin'`, then `himem install`.\n", 1)
	p.environment = append(p.environment, "COLORTERM=truecolor")
	terminal := func() string {
		r := p.finish(exec.Command("/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", `stty cols 60 </dev/tty && exec /bin/bash <"$1"`, "sh", p.stand+"/install.sh"))
		return strings.ReplaceAll(r.stdout, "\r\n", "\n")
	}
	const off, yellow, red = "\x1b[0m", "\x1b[48;2;255;201;31;38;2;12;12;12m", "\x1b[48;2;255;59;20;38;2;12;12;12m"
	says(t, terminal(),
		"  \x1b[1m"+yellow+" himem "+off+"  Installing v0.2.0\n",
		"Downloading…"+off+"\r\x1b[K  "+yellow+"  "+off+"  himem v0.2.0, and its checksum matches\n",
		"  "+yellow+"  "+off+"  Registered dev.himem with launchd, which starts it\n  "+yellow+"  "+off+"  when a command needs it\n",
		"  "+yellow+"  "+off+"  2 tools have a shim\n",
		"  \x1b[2mskip  the rest"+off+"\n",
		"  "+red+"  "+off+"  FAIL  no shim for make. Run `himem install`.\n",
		"  "+red+"  "+off+"  FAIL  ~/.zlogin is read-only. Run\n  "+red+"  "+off+"        `chmod u+w '/Users/a  b/.zlogin'`, then\n  "+red+"  "+off+"        `himem install`.\n",
		"  \x1b[1m"+red+" Not ready "+off+"  Do what the FAIL lines say, then check again:\n")

	p.environment = append(p.environment, "NO_COLOR=1")
	if got := terminal(); strings.Contains(got, "\x1b") {
		t.Errorf("NO_COLOR: %q", got)
	}
}

func TestScriptInstallsTheRealHimem(t *testing.T) {
	t.Parallel()
	label := fmt.Sprintf("dev.himem.lab.script-%d", os.Getpid())
	bin := filepath.Join(t.TempDir(), "himem")
	build := exec.Command("go", "build", "-ldflags", "-X main.label="+label, "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	version, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	tag := strings.TrimSpace(string(version))
	himem, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	script := installScript(t)
	g := serve(t, tag)
	g.publish(t, himem)
	p := newPerson(t, g)
	for _, dir := range []string{".claude", ".codex"} {
		if err := os.Mkdir(filepath.Join(p.home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	linked := p.home + "-link"
	if err := os.Symlink(p.home, linked); err != nil {
		t.Fatal(err)
	}
	p.environment = append(p.environment, "HOME="+linked)
	t.Cleanup(func() {
		uninstall := exec.Command(p.home+"/.himem/bin/himem", "uninstall")
		uninstall.Env = p.environment
		if out, err := uninstall.CombinedOutput(); err != nil {
			t.Errorf("uninstall: %v\n%s", err, out)
		}
		job := fmt.Sprintf("gui/%d/%s", os.Getuid(), label)
		known := exec.Command("/bin/launchctl", "print", job)
		if _ = known.Run(); known.ProcessState.ExitCode() != 113 {
			t.Errorf("launchd still knows %s", job)
			_ = exec.Command("/bin/launchctl", "bootout", job).Run()
		}
	})

	first := p.pipeInto("/bin/bash", script)
	if first.exit != 0 || strings.Contains(first.stdout, "FAIL") {
		t.Fatalf("exit %d\n%s%s", first.exit, first.stdout, first.stderr)
	}
	says(t, first.stdout, "  himem  Installing "+tag+"\n",
		"  ok    Registered "+label+" with launchd",
		"  ok    A Claude Code command finds the shims\n",
		"  ok    A Codex command (zsh -c) finds the shims\n",
		"  Ready  Start a new agent session.")

	downloaded := len(g.downloads())
	second := p.pipeInto("/bin/bash", script)
	if second.exit != 0 || len(g.downloads()) != downloaded {
		t.Errorf("exit %d, downloads %q\n%s%s", second.exit, g.downloads(), second.stdout, second.stderr)
	}
	says(t, second.stdout, "  himem  "+tag+" is the latest version\n", "  ok    Nothing changed\n",
		"  Ready  You have the latest himem.\n")
	t.Logf("first run:\n%ssecond run:\n%s", first.stdout, second.stdout)
}
