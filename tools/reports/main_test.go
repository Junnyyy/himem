package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Junnyyy/himem/internal/mac"
	"github.com/Junnyyy/himem/internal/sched"
	"github.com/Junnyyy/himem/internal/state"
	"github.com/Junnyyy/himem/internal/top"
	"github.com/Junnyyy/himem/internal/words"
)

var (
	testerMac = top.Mac{Model: "Mac16,12", System: "27.2.1", CPUs: 10, RAM: 16 * sched.GiB}
	paris     = time.FixedZone("", 3600)
	made      = time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)
	afternoon = time.Date(2026, 12, 29, 15, 0, 0, 0, paris)
)

func TestMain(m *testing.M) {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_PREFIX"} {
		os.Unsetenv(name)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		os.Setenv("GIT_"+who+"_NAME", "Test")
		os.Setenv("GIT_"+who+"_EMAIL", "test@example.com")
	}
	os.Exit(m.Run())
}

func git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func clone(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main", "--template=")
	if err := os.CopyFS(filepath.Join(repo, ".githooks"), os.DirFS("../../.githooks")); err != nil {
		t.Fatal(err)
	}
	return repo
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func lines(t *testing.T, values ...state.Run) string {
	t.Helper()
	var b strings.Builder
	for _, v := range values {
		if err := json.NewEncoder(&b).Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func reportText(t *testing.T, when time.Time, now *state.State, checks string, runs ...state.Run) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "runs.jsonl"), lines(t, runs...))
	if now != nil {
		me, err := mac.ReadUsage(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		now.Jobs = slices.Clone(now.Jobs)
		for i := range now.Jobs {
			now.Jobs[i].PID, now.Jobs[i].ProcessStart = me.PID, me.Start
		}
		data, err := json.Marshal(now)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "state.json"), string(data))
	}
	var b strings.Builder
	if err := top.Report(&b, testerMac, dir, "/Users/sam", checks); err != nil {
		t.Fatal(err)
	}
	first, rest, _ := strings.Cut(b.String(), "\n")
	title, _, _ := strings.Cut(first, ", ")
	return title + ", " + when.Format("2 January 2006, 15:04") + "\n" + rest
}

func added(t *testing.T, text string) (saved, said, store, name string) {
	t.Helper()
	repo, store := clone(t), filepath.Join(t.TempDir(), "store")
	file := filepath.Join(t.TempDir(), "received.txt")
	write(t, file, text)
	var out strings.Builder
	if err := add(&out, repo, store, file); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(store)
	if err != nil || len(entries) != 1 {
		t.Fatal("one saved file:", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(store, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	return string(data), out.String(), store, strings.TrimSuffix(entries[0].Name(), ".json")
}

func shown(t *testing.T, store, name, when string) string {
	t.Helper()
	var out strings.Builder
	if err := show(&out, store, name, when); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

type canaries struct{ words []string }

func (c *canaries) next() string {
	shapes := []string{"orchidzq%d", "Hunter2!zq%d", "ghp_zq%dAbC9", "zq%d@example.com", "/Users/zq%d/secret.pem"}
	word := fmt.Sprintf(shapes[len(c.words)%len(shapes)], len(c.words))
	c.words = append(c.words, word)
	return word
}

func (c *canaries) fill(v reflect.Value) {
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(afternoon))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(c.next())
	case reflect.Int, reflect.Int64:
		v.SetInt(int64(time.Minute))
	case reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float64:
		v.SetFloat(1)
	case reflect.Bool:
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		c.fill(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				c.fill(v.Field(i))
			}
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		fallthrough
	case reflect.Array:
		for i := range v.Len() {
			c.fill(v.Index(i))
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		c.fill(key)
		c.fill(value)
		v.SetMapIndex(key, value)
	default:
		panic("fill cannot make a " + v.Kind().String())
	}
}

func TestNoPrivateWordGetsOut(t *testing.T) {
	c := &canaries{}
	var now state.State
	var runs []state.Run
	c.fill(reflect.ValueOf(&now).Elem())
	c.fill(reflect.ValueOf(&runs).Elem())
	now.Version = state.Version
	now.Jobs[0].Started = time.Time{}

	checks := fmt.Sprintf("FAIL  no shim for %s, %s. Run `himem install`.\nok    %s\n", c.next(), c.next(), c.next())
	text := reportText(t, made, &now, checks, runs...)

	head, rest, _ := strings.Cut(text, "\n")
	_, rest, _ = strings.Cut(rest, "\n")
	text = fmt.Sprintf("Hello %s\n%s\nhimem %s on %s, 8 cores, 16.0 GB, macOS %s\n%s", c.next(), head, c.next(), c.next(), c.next(), rest)
	raw, err := json.Marshal(now)
	if err != nil {
		t.Fatal(err)
	}
	before, after, _ := strings.Cut(text, "\nSTATE\n")
	_, after, _ = strings.Cut(after, "\n")
	text = before + "\nSTATE\n" + string(raw) + "\n" + after
	extra := fmt.Sprintf(`{"Command":"make %s","Folder":%q,%q:1}`, c.next(), c.next(), c.next())
	text += extra + "\n{\"Command\":\"" + c.next() + "\n-- \n" + c.next() + "\n"
	for _, word := range c.words {
		if !strings.Contains(text, word) {
			t.Error("the report does not hold", word)
		}
	}

	saved, said, store, name := added(t, text)
	for what, out := range map[string]string{
		"the saved file": saved, "add": said,
		"show": shown(t, store, name, ""), "show with a time": shown(t, store, name, "29 Dec 15:00"),
		"show with replay": shown(t, store, name, "replay"),
	} {
		if i := strings.Index(out, "zq"); i >= 0 {
			t.Errorf("%s holds a private word: %q", what, out[max(0, i-60):min(len(out), i+30)])
		}
	}
}

func TestErrorsRepeatNothing(t *testing.T) {
	good := reportText(t, made, nil, "", state.Run{Command: "make"})
	head, rest, _ := strings.Cut(good, "\n")
	title, _, _ := strings.Cut(head, ", ")
	for _, text := range []string{
		"hunter2zq", title + ", hunter2zq\n" + rest, head + "\nhunter2zq\n",
		"hunter2zq\n" + strings.Replace(rest, "RUNS", "hunter2zq", 1),
	} {
		repo, store := clone(t), t.TempDir()
		file := filepath.Join(t.TempDir(), "received.txt")
		write(t, file, text)
		var out strings.Builder
		err := add(&out, repo, store, file)
		if err == nil || !strings.Contains(err.Error(), "not a himem report") || strings.Contains(err.Error()+out.String(), "zq") {
			t.Errorf("%q: error %v, output %q", text[:min(40, len(text))], err, out.String())
		}
		if entries, _ := os.ReadDir(store); len(entries) != 0 {
			t.Error("it saved something", entries)
		}
	}
}

func TestErrorsDoNotNameTheFile(t *testing.T) {
	closed := filepath.Join(t.TempDir(), "orchidzq.txt")
	write(t, closed, "")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{closed: "macOS refuses access", closed + ".absent": "no such file", filepath.Dir(closed): "is a directory"} {
		err := add(io.Discard, clone(t), t.TempDir(), file)
		if err == nil || strings.Contains(complaint(err), filepath.Dir(closed)) || !strings.Contains(complaint(err), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
}

func TestNumbersSurvive(t *testing.T) {
	run := state.Run{
		Build: "v0.1.0-beta.1", Command: "cargo test", Submitted: afternoon, Wait: 90 * time.Second, Reason: sched.NeedsMemory,
		StartReason: sched.Alone, StartRoom: -sched.GiB,
		Estimate: sched.Estimate{Memory: 2 * sched.GiB}, Run: sched.Run{Peak: 5 * sched.GiB, Duration: time.Minute},
		Exit: 137, LowestFree: sched.GiB, SwapOut: 3 * sched.MiB, Pressure: 2, Thermal: 1, Slowed: true,
		CompressorShare: 44, HighestCompressorShare: 61, Session: "4711/1798761600123456",
		Growth: []state.Growth{{After: 50 * time.Second, CPU: 2 * time.Minute, Highest: 5 * sched.GiB}},
	}
	saved, _, _, _ := added(t, reportText(t, made, nil, "", run))
	var got Report
	if err := json.Unmarshal([]byte(saved), &got); err != nil {
		t.Fatal(err)
	}
	want := run
	want.Submitted = time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	if !reflect.DeepEqual(got.Runs, []state.Run{want}) || !got.Made.Equal(made) {
		t.Errorf("got %+v, made %v", got.Runs, got.Made)
	}
	if got := (top.Mac{Model: got.Mac, System: got.MacOS, CPUs: got.Cores, RAM: sched.Bytes(got.GB) * sched.GiB}); got != testerMac {
		t.Errorf("the Mac is %v, want %v", got, testerMac)
	}
}

func TestKnownWordsStay(t *testing.T) {
	r := Report{Runs: []state.Run{
		{Command: "pnpm build:acme"}, {Command: "make /Users/sam/code/app"}, {Command: "cargo test hunter2"},
		{Command: "pnpm run typecheck acme"}, {Command: "npm test REMOVED pa.ss-dev"},
	}, Failed: []string{"FAIL  no shim for cargo, acme. Run `himem install`."}}
	replaced := scrub(&r)
	var got []string
	for _, run := range r.Runs {
		got = append(got, run.Command)
	}
	want := []string{"pnpm build:word1", "make word2", "cargo test word3", "pnpm run typecheck word1", "npm test REMOVED word4"}
	if !slices.Equal(got, want) || replaced != 4 {
		t.Errorf("replaced %d: %q", replaced, got)
	}
	if want := "FAIL  no shim for cargo, word1. Run `himem install`."; r.Failed[0] != want {
		t.Errorf("%q, want %q", r.Failed[0], want)
	}
}

func TestComplaintNeverLooksLikeADenial(t *testing.T) {
	file := filepath.Join(t.TempDir(), "closed.txt")
	write(t, file, "")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	err := add(io.Discard, clone(t), t.TempDir(), file)
	if err == nil || words.Denial.MatchString(complaint(err)) || !strings.Contains(complaint(err), "macOS refuses access") {
		t.Errorf("%v became %q", err, complaint(err))
	}
}

func TestModelsOfMacs(t *testing.T) {
	for model, want := range map[string]string{"Mac16,12": "Mac16,12", "VirtualMac2,1": "VirtualMac2,1", "Mac16,12 of Sam": "", "SamsMac1,1": ""} {
		r := Report{Mac: model}
		if scrub(&r); r.Mac != want {
			t.Errorf("%q became %q", model, r.Mac)
		}
	}
}

func TestMailedReport(t *testing.T) {
	text := reportText(t, made, nil, "", state.Run{Command: "make"})
	mailed := "\ufeffHere you go.\n\n" + text + "{\"Command\":\"cut o\n\nSent from my phone\n"
	plain, err := parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	got, err := parse([]byte(strings.ReplaceAll(mailed, "\n", "\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	if got.Damaged != 1 {
		t.Error("damaged lines:", got.Damaged)
	}
	got.Damaged = 0
	if !reflect.DeepEqual(got, plain) {
		t.Errorf("got %+v, want %+v", got, plain)
	}
}

func TestAddTwice(t *testing.T) {
	repo, store := clone(t), filepath.Join(t.TempDir(), "store")
	file := filepath.Join(t.TempDir(), "received.txt")
	text := reportText(t, made, nil, "", state.Run{Command: "make acme"})
	write(t, file, text)
	var first, second strings.Builder
	var saved []string
	for _, out := range []*strings.Builder{&first, &second} {
		if err := add(out, repo, store, file); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(store)
		for _, e := range entries {
			data, _ := os.ReadFile(filepath.Join(store, e.Name()))
			saved = append(saved, e.Name()+"\n"+string(data))
			if info, _ := e.Info(); info.Mode().Perm() != 0o600 {
				t.Error("mode", info.Mode())
			}
		}
	}
	if len(saved) != 2 || saved[0] != saved[1] || !strings.HasPrefix(saved[0], "2026-12-29-") {
		t.Error("saved:", saved)
	}
	if info, _ := os.Stat(store); info.Mode().Perm() != 0o700 {
		t.Error("mode of the store", info.Mode())
	}
	if now, _ := os.ReadFile(file); string(now) != text {
		t.Error("the received file has changed")
	}
	if !strings.Contains(first.String(), "Put the guard in") || strings.Contains(second.String(), "Put the guard") {
		t.Errorf("first:\n%s\nsecond:\n%s", &first, &second)
	}
}

func TestHooksRepairsAClosedHook(t *testing.T) {
	repo := clone(t)
	if err := hooks(io.Discard, repo); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"guard", "pre-commit", "pre-push"} {
		path := filepath.Join(repo, ".git", "hooks", name)
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := hooks(io.Discard, repo); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o755 {
			t.Errorf("git skips %s: %v, %v", name, info.Mode(), err)
		}
	}
}

func TestAddNeedsTheHooks(t *testing.T) {
	file := filepath.Join(t.TempDir(), "received.txt")
	write(t, file, reportText(t, made, nil, ""))
	try := func(repo string) error {
		store := t.TempDir()
		err := add(io.Discard, repo, store, file)
		if entries, _ := os.ReadDir(store); (err == nil) != (len(entries) == 1) {
			t.Errorf("error %v, and it saved %v", err, entries)
		}
		return err
	}
	if err := try(t.TempDir()); err == nil || !strings.Contains(err.Error(), "your clone of himem") {
		t.Error("outside a clone:", err)
	}

	elsewhere := clone(t)
	git(t, elsewhere, "config", "core.hooksPath", "elsewhere")
	err := try(elsewhere)
	if err == nil {
		t.Fatal("git takes its hooks from another folder")
	}
	_, advice, _ := strings.Cut(err.Error(), "core.hooksPath \"")
	advice, _, _ = strings.Cut(advice, "\"")
	git(t, elsewhere, "config", "core.hooksPath", advice)
	if err := try(elsewhere); err != nil {
		t.Error("its advice does not help:", err)
	}
}

func TestHooksKeepsAPersonsOwn(t *testing.T) {
	for name, make := range map[string]func(path string) error{
		"hook": func(path string) error { return os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755) },
		"combined hook": func(path string) error {
			return os.WriteFile(path, []byte("#!/bin/sh\n./lint\n# himem guard: too\n"), 0o755)
		},
		"closed hook":   func(path string) error { return os.WriteFile(path, []byte("#!/bin/sh\n"), 0o311) },
		"dangling link": func(path string) error { return os.Symlink("absent", path) },
	} {
		repo := clone(t)
		path := filepath.Join(repo, ".git", "hooks", "pre-push")
		write(t, filepath.Join(filepath.Dir(path), "other"), "")
		if err := make(path); err != nil {
			t.Fatal(err)
		}
		before, _ := os.Lstat(path)
		if err := hooks(io.Discard, repo); err == nil || !strings.Contains(err.Error(), "a hook of your own") {
			t.Errorf("%s: error %v", name, err)
		}
		if after, err := os.Lstat(path); err != nil || !os.SameFile(before, after) {
			t.Errorf("%s: it was replaced", name)
		}
	}
}
