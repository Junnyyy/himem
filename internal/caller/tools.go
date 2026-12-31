// Package caller identifies heavy commands and waits in the process that will exec the tool.
package caller

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// A rule returns the family suffix and whether to schedule the command.
// An empty suffix groups all invocations of a single-purpose tool.
type rule func(t tool, args []string) (suffix string, heavy bool)

type tool struct {
	match    rule
	verbs    string // what subcommands accepts
	values   string // options before the verb that take a separate value, besides the common ones
	queries  string // arguments, in any place, that make it only answer or print
	external bool   // work runs outside the observed process tree
	npm      bool   // needs `run` before the name of a script
	bare     bool   // installs when it gets no arguments
	servers  string
}

const dockerValues = "-f --file --env-file --profile --log-level -l --project-name --project-directory --ansi --parallel --builder"

const gradleValues = "-x --exclude-task --configuration --dependency --tests --console --max-workers " +
	"-b --build-file --project-dir -g --gradle-user-home -I --init-script -P --project-prop -D --system-prop"

const goRunValues = "-asmflags -buildmode -compiler -covermode -coverpkg -exec -gccgoflags -gcflags -installsuffix " +
	"-ldflags -mod -modfile -overlay -pgo -pkgdir -tags --tags -toolexec"

var tools = map[string]tool{
	"cargo":      {match: cargo, verbs: "build b test t run r check c bench clippy doc install rustc rustdoc fix nextest llvm-cov tarpaulin expand watch", values: "-Z"},
	"go":         {match: golang, verbs: "build test run install vet generate tool", values: goRunValues},
	"swift":      {match: swift, verbs: "build test run package", queries: "--show-bin-path"},
	"xcodebuild": {match: build, queries: "-list -showsdks -showBuildSettings -showdestinations -version -help"},
	"make":       {match: build, queries: "-n --dry-run --just-print --recon -q --question"},
	"ninja":      {match: build, queries: "-n -t"},
	"cmake":      {match: cmake},
	"gradle":     {match: gradle, external: true, values: gradleValues, queries: "--continuous -t --stop --status --dry-run -m --help"},
	"gradlew":    {match: gradle, external: true, values: gradleValues, queries: "--continuous -t --stop --status --dry-run -m --help"},
	"mvn":        {match: build},
	"bazel":      {match: subcommands, external: true, verbs: "build test run coverage mobile-install", values: "--output_user_root --max_idle_secs"},
	"docker":     {match: docker, external: true, values: dockerValues, queries: "--print --check --call=check --call=outline --call=targets"},
	"npm":        {match: packages, values: "-w", npm: true},
	"pnpm":       {match: packages},
	"yarn":       {match: packages, bare: true},
	"bun":        {match: packages},
	"npx":        {match: runner, queries: "--stdio"}, // a language server or an MCP server
	"bunx":       {match: runner, queries: "--stdio"},
	"node":       {match: node},
	"vitest":     {match: build},
	"jest":       {match: build},
	"mocha":      {match: build},
	"playwright": {match: subcommands, verbs: "test install install-deps"},
	"turbo":      {match: runner},
	"nx":         {match: runner},
	"vite":       {match: build},
	"next":       {match: subcommands, verbs: "build dev start lint typegen experimental-compile", servers: "start"},
	"tsc":        {match: build, queries: "--showConfig --init"},
	"eslint":     {match: build, queries: "--print-config"},
	"pytest":     {match: build},
	"tox":        {match: build},
	"uv":         {match: uv, verbs: "run sync build tool", values: "--cache-dir --config-file"},
	"pod":        {match: subcommands, verbs: "install update"},
	"fastlane":   {match: runner},
	"flutter":    {match: subcommands, verbs: "build test run drive analyze pub", values: "-d --device-id"},
}

func External(name string) bool { return tools[name].external }

func Tools() []string { return slices.Sorted(maps.Keys(tools)) }

func IsTool(name string) bool { return tools[name].match != nil }

func Words() []string {
	words := Tools()
	for _, t := range tools {
		words = append(words, strings.Fields(t.verbs+" "+t.servers)...)
	}
	return words
}

// Family is empty for a command that should bypass himem.
func Family(argv []string) string {
	family, _ := classify(argv)
	return family
}

// Serves reports whether a command is a server that soon reaches its usual memory. A script name does
// not show that, because `npm start` can build first. A dev server compiles when someone opens a page.
func Serves(argv []string) bool {
	_, serves := classify(argv)
	return serves
}

func classify(argv []string) (family string, serves bool) {
	if len(argv) == 0 {
		return "", false
	}
	name := Name(argv[0])
	t, args := tools[name], argv[1:]
	if t.match == nil {
		return "", false
	}
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "--version", "-version", "help", "version":
			return "", false
		case "-V": // Maven and Gradle print the version and go on with the build
			if name != "mvn" && !strings.HasPrefix(name, "gradle") {
				return "", false
			}
		case "-v":
			if len(args) == 1 && name != "pytest" && name != "tox" && name != "ninja" {
				return "", false
			}
		}
		if name == "cargo" && strings.HasPrefix(args[0], "+") {
			args = args[1:]
		}
	}
	if slices.ContainsFunc(args, func(a string) bool { return has(t.queries, a) }) {
		return "", false
	}
	suffix, heavy := t.match(t, args)
	if !heavy {
		return "", false
	}
	if inner := tools[suffix]; inner.match != nil && (name == "npx" || name == "bunx") {
		_, rest := t.verb(args)
		if verb, heavy := inner.match(inner, rest); heavy && verb != "" {
			return name + " " + suffix + " " + verb, has(inner.servers, verb)
		}
	}
	if suffix != "" {
		return name + " " + suffix, has(t.servers, suffix)
	}
	return name, false
}

// has looks for a word in a list that is written as one string.
func has(list, word string) bool { return slices.Contains(strings.Fields(list), word) }

const commonValues = "-C --cwd --dir --prefix -F --filter --filter-prod --workspace --userconfig --registry --cache " +
	"--location --package -p --color --config -c --context -H --host --package-path --project --directory --sdk " +
	"--output_base --bazelrc --host_jvm_args --loglevel --reporter"

// verb returns the first argument that is neither an option nor the value of one, and the rest.
func (t tool) verb(args []string) (string, []string) {
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		if !strings.HasPrefix(a, "-") {
			return a, args
		}
		if len(args) > 0 && (has(commonValues, a) || has(t.values, a)) {
			args = args[1:]
		}
	}
	return "", nil
}

// asks is for what follows a verb, as in `cargo build --release --help`. Behind the first word
// that is not an option, it can belong to the program that the command runs. `--version` also
// takes a value, as in `cargo install --version 1.2 tool`.
func asks(rest []string) bool {
	if len(rest) == 1 && rest[0] == "--version" {
		return true
	}
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") || a == "--" {
			return false
		}
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func build(tool, []string) (string, bool) { return "", true }

func cmake(_ tool, args []string) (string, bool) { return "", slices.Contains(args, "--build") }

func subcommands(t tool, args []string) (string, bool) {
	v, rest := t.verb(args)
	return v, has(t.verbs, v) && !asks(rest)
}

func cargo(t tool, args []string) (string, bool) {
	if v, rest := t.verb(args); v == "install" && slices.Contains(rest, "--list") {
		return "", false
	}
	return subcommands(t, args)
}

func golang(t tool, args []string) (string, bool) {
	family, heavy := subcommands(t, args)
	if family == "run" {
		_, rest := t.verb(args)
		if program, _ := t.verb(rest); program != "" {
			family += " " + program
		}
	}
	return family, heavy
}

func swift(t tool, args []string) (string, bool) {
	v, rest := t.verb(args)
	if v == "package" {
		what, _ := t.verb(rest)
		if has("init describe dump-package show-dependencies tools-version completion-tool config edit unedit reset clean", what) {
			return "", false
		}
	}
	return subcommands(t, args)
}

func uv(t tool, args []string) (string, bool) {
	v, rest := t.verb(args)
	if v == "tool" {
		what, _ := t.verb(rest)
		return v, has("run install upgrade", what)
	}
	return subcommands(t, args)
}

func gradle(t tool, args []string) (string, bool) {
	for len(args) > 0 {
		task, rest := t.verb(args)
		args = rest
		if i := strings.LastIndexByte(task, ':'); i >= 0 {
			task = task[i+1:]
		}
		if task == "buildEnvironment" {
			continue
		}
		for _, action := range []string{"assemble", "build", "test", "check", "compile", "bundle", "lint", "publish", "install", "integrationTest", "connectedAndroidTest", "jar", "bootJar", "shadowJar", "detekt", "kapt", "ksp"} {
			if tail, ok := strings.CutPrefix(task, action); ok && (tail == "" || tail[0] >= 'A' && tail[0] <= 'Z') {
				return action, true
			}
		}
	}
	return "", false
}

func docker(t tool, args []string) (string, bool) {
	v, rest := t.verb(args)
	if v == "buildx" || v == "image" || v == "compose" {
		v, rest = t.verb(rest)
	}
	// Without -d it need not end.
	if v == "up" && slices.Contains(rest, "--build") && slices.ContainsFunc(rest, func(a string) bool { return has("-d --detach --wait", a) }) {
		v = "build"
	}
	return v, (v == "build" || v == "bake") && !asks(rest)
}

func runner(t tool, args []string) (string, bool) {
	v, rest := t.verb(args)
	if v == "run" {
		v, rest = t.verb(rest)
	}
	return v, !asks(rest) && !has("show report list daemon ls info login logout link unlink telemetry lanes", v)
}

func packages(t tool, args []string) (string, bool) {
	v, rest := t.verb(args)
	if v == "workspace" {
		_, rest = t.verb(rest)
		v, rest = t.verb(rest)
	}
	switch v {
	case "run", "run-script":
		v, rest = t.verb(rest)
		return v, v != "" && (!t.npm || !asks(rest)) // the others hand --help to the script and run it
	case "exec", "dlx", "x":
		v, rest = t.verb(rest)
		return v, v != "" && !asks(rest)
	case "workspaces": // of Yarn
		v, _ = t.verb(rest)
		return "workspaces", has("foreach run focus", v)
	case "list", "ls", "why", "outdated", "info", "view", "show", "help", "config", "root", "bin", "prefix",
		"whoami", "ping", "get", "set", "login", "logout", "audit", "fund", "link", "unlink",
		"completion", "completions", "version", "versions", "cache", "store", "init", "publish", "unpublish", "dist-tag",
		"owner", "search", "docs", "repo", "explain", "env", "prune", "patch", "pm":
		return "", false
	case "":
		return "install", t.bare
	case "clean-install", "install-clean", "ic":
		v = "ci"
	case "it", "install-test", "cit", "install-ci-test":
		v = "test"
	case "install", "i", "ci", "add", "update", "upgrade", "remove", "uninstall", "rebuild", "test", "t",
		"start", "stop", "restart", "build", "dev", "lint", "pack", "prepare", "create":
	default:
		return v, !t.npm && !asks(rest) // pnpm, yarn and bun accept script names without "run".
	}
	return v, !asks(rest)
}

func node(_ tool, args []string) (string, bool) {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "-e", "--eval", "-p", "--print":
			return "", false
		case "--test":
			return "test", true
		case "-r", "--require", "--import", "--loader", "--experimental-loader", "--env-file",
			"--test-reporter", "--test-reporter-destination", "--test-name-pattern", "-C", "--conditions":
			if len(args) > 0 {
				args = args[1:]
			}
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			name := filepath.Base(arg)
			if ext := filepath.Ext(name); has(".js .mjs .cjs", ext) {
				name = strings.TrimSuffix(name, ext)
			}
			return name, has("jest vitest mocha playwright ava tap", name)
		}
	}
	return "", false
}
