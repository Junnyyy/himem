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
type rule func([]string) (string, bool)

type tool struct {
	match    rule
	external bool // work runs outside the observed process tree
}

var tools = map[string]tool{
	"cargo":      {match: subcommands("build b test t run r check c bench clippy doc install rustc rustdoc fix nextest llvm-cov tarpaulin expand watch")},
	"go":         {match: subcommands("build test run install vet generate tool")},
	"swift":      {match: subcommands("build test run package")},
	"xcodebuild": {match: build},
	"make":       {match: build},
	"ninja":      {match: build},
	"cmake":      {match: flag("--build")},
	"gradle":     {match: gradle, external: true},
	"gradlew":    {match: gradle, external: true},
	"mvn":        {match: build},
	"bazel":      {match: subcommands("build test run coverage mobile-install")},
	"docker":     {match: docker, external: true},
	"npm":        {match: packages("npm")},
	"pnpm":       {match: packages("pnpm")},
	"yarn":       {match: packages("yarn")},
	"bun":        {match: packages("bun")},
	"npx":        {match: runner},
	"bunx":       {match: runner},
	"node":       {match: node},
	"vitest":     {match: build},
	"jest":       {match: build},
	"mocha":      {match: build},
	"playwright": {match: subcommands("test install install-deps")},
	"turbo":      {match: runner},
	"nx":         {match: runner},
	"vite":       {match: build},
	"next":       {match: subcommands("build dev start lint typegen experimental-compile")},
	"tsc":        {match: build},
	"eslint":     {match: build},
	"pytest":     {match: build},
	"tox":        {match: build},
	"uv":         {match: subcommands("run sync build tool")},
	"pod":        {match: subcommands("install update")},
	"fastlane":   {match: runner},
	"flutter":    {match: subcommands("build test run drive analyze pub")},
}

func External(name string) bool { return tools[name].external }

func Tools() []string { return slices.Sorted(maps.Keys(tools)) }

func IsTool(name string) bool { return tools[name].match != nil }

// Family is empty for a command that should bypass himem.
func Family(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	name := filepath.Base(argv[0])
	match := tools[name].match
	if match == nil {
		return ""
	}
	args := argv[1:]
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "--version", "-version", "-V", "help", "version":
			return ""
		case "-v":
			if len(args) == 1 && name != "pytest" && name != "tox" && name != "ninja" {
				return ""
			}
		}
		if name == "cargo" && strings.HasPrefix(args[0], "+") {
			args = args[1:]
		}
	}
	suffix, heavy := match(args)
	if !heavy {
		return ""
	}
	if suffix != "" {
		return name + " " + suffix
	}
	return name
}

func build([]string) (string, bool) { return "", true }

func flag(want string) rule {
	return func(args []string) (string, bool) {
		return "", slices.Contains(args, want)
	}
}

// Only options that take a separate value need to be known to find the verb.
func verb(args []string) (string, []string) {
	for len(args) > 0 {
		a := args[0]
		args = args[1:]
		if !strings.HasPrefix(a, "-") {
			return a, args
		}
		switch a {
		case "-C", "--cwd", "--dir", "--prefix", "-F", "--filter", "--filter-prod", "--workspace",
			"--userconfig", "--registry", "--cache", "--location", "--package", "-p", "--color",
			"--config", "-c", "--context", "-H", "--host", "--package-path", "--project", "--directory",
			"--sdk", "--output_base", "--bazelrc", "--host_jvm_args", "--loglevel", "--reporter":
			if len(args) > 0 {
				args = args[1:]
			}
		}
	}
	return "", nil
}

func subcommands(names string) rule {
	all := strings.Fields(names)
	return func(args []string) (string, bool) {
		v, _ := verb(args)
		return v, slices.Contains(all, v)
	}
}

func gradle(args []string) (string, bool) {
	for _, a := range args {
		if a == "--continuous" || a == "-t" || a == "--stop" || a == "--status" || a == "--dry-run" {
			return "", false
		}
	}
	for len(args) > 0 {
		task, rest := verb(args)
		args = rest
		if i := strings.LastIndexByte(task, ':'); i >= 0 {
			task = task[i+1:]
		}
		for _, action := range []string{"assemble", "build", "test", "check", "compile", "bundle", "lint", "publish", "install", "integrationTest", "connectedAndroidTest", "jar", "bootJar", "shadowJar", "detekt", "kapt", "ksp"} {
			if tail, ok := strings.CutPrefix(task, action); ok && (tail == "" || tail[0] >= 'A' && tail[0] <= 'Z') {
				return action, true
			}
		}
	}
	return "", false
}

func docker(args []string) (string, bool) {
	v, rest := verb(args)
	if v == "buildx" || v == "image" || v == "compose" {
		v, _ = verb(rest)
	}
	return v, v == "build" || v == "bake"
}

func runner(args []string) (string, bool) {
	v, rest := verb(args)
	if v == "run" {
		v, _ = verb(rest)
	}
	return v, true
}

func packages(tool string) rule {
	return func(args []string) (string, bool) {
		if tool == "npm" && len(args) > 1 && args[0] == "-w" {
			args = args[2:]
		}
		v, rest := verb(args)
		if v == "workspace" {
			_, rest = verb(rest)
			v, rest = verb(rest)
		}
		switch v {
		case "run", "run-script", "exec", "dlx", "x":
			v, _ = verb(rest)
			return v, v != ""
		case "list", "ls", "why", "outdated", "info", "view", "show", "help", "config", "root", "bin", "prefix",
			"whoami", "ping", "get", "set", "login", "logout", "audit", "fund", "link", "unlink",
			"completion", "version", "versions", "cache", "store", "init", "publish", "unpublish", "dist-tag",
			"owner", "search", "docs", "repo", "explain", "env", "prune", "patch", "workspaces":
			return "", false
		case "":
			return "install", tool == "yarn"
		case "install", "i", "ci", "add", "update", "upgrade", "remove", "uninstall", "rebuild", "test", "t",
			"start", "stop", "restart", "build", "dev", "lint", "pack", "prepare", "create":
			return v, true
		}
		return v, tool != "npm" // pnpm, yarn and bun accept script names without "run".
	}
}

func node(args []string) (string, bool) {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "-e", "--eval", "-p", "--print":
			return "", false
		case "-r", "--require", "--import", "--loader", "--experimental-loader":
			if len(args) > 0 {
				args = args[1:]
			}
			continue
		}
		if arg == "--test" {
			return "test", true
		}
		if !strings.HasPrefix(arg, "-") {
			name := strings.TrimSuffix(filepath.Base(arg), ".js")
			return name, slices.Contains([]string{"jest", "vitest", "mocha", "playwright", "ava", "tap"}, name)
		}
	}
	return "", false
}
