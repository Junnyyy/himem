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

var tools = map[string]rule{
	"cargo":      subcommands("build b test t run r check c bench clippy doc install rustc rustdoc fix nextest llvm-cov tarpaulin expand watch"),
	"go":         subcommands("build test run install vet generate tool"),
	"swift":      subcommands("build test run package"),
	"xcodebuild": build,
	"make":       build,
	"ninja":      build,
	"cmake":      flag("--build"),
	"gradle":     build,
	"gradlew":    build,
	"mvn":        build,
	"bazel":      subcommands("build test run coverage mobile-install"),
	"docker":     docker,
	"npm":        packages("npm"),
	"pnpm":       packages("pnpm"),
	"yarn":       packages("yarn"),
	"bun":        packages("bun"),
	"npx":        runner,
	"bunx":       runner,
	"node":       node,
	"vitest":     build,
	"jest":       build,
	"mocha":      build,
	"playwright": subcommands("test install install-deps"),
	"turbo":      runner,
	"nx":         runner,
	"vite":       build,
	"next":       subcommands("build dev start lint typegen experimental-compile"),
	"tsc":        build,
	"eslint":     build,
	"pytest":     build,
	"tox":        build,
	"uv":         subcommands("run sync build tool"),
	"pod":        subcommands("install update"),
	"fastlane":   runner,
	"flutter":    subcommands("build test run drive analyze pub"),
}

func Tools() []string { return slices.Sorted(maps.Keys(tools)) }

func IsTool(name string) bool { return tools[name] != nil }

// Family is empty for a command that should bypass himem.
func Family(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	name := filepath.Base(argv[0])
	match := tools[name]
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
