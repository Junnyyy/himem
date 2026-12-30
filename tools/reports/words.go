package main

import (
	"slices"
	"strings"

	"github.com/Junnyyy/himem/internal/caller"
)

const generic = "typecheck format fmt e2e unit integration coverage preview storybook generate codegen " +
	"migrate seed deploy release prepare all clean web api server client REMOVED " +
	"add bake buildx ci compose dlx exec foreach i image run-script update upgrade workspace workspaces x " +
	"astro biome cypress esbuild knip prettier prisma rollup ts-node tsx webpack"

var commandWords = set(caller.Words(), strings.Fields(generic))

const punctuation = "`',.;:()>"

const setupWords = "& && -N -c -extract -f -lc -o -p -r /bin/zsh /clear /usr/bin/plutil AGENTS.md AGENTS.override.md Add " +
	"Added Agent Allow Claude Code Codex Commands Complete Copy Correct Corrected Created Delete Deleted " +
	"Done Extensions FAIL General Get If Install Items JSON LaunchAgents Left Library Log Login Look " +
	"Mac's Make Move Not Nothing OpenCode PATH ProgramArguments.0 Put RCS Registered Remove Removed " +
	"Replace Run SessionStart Settings Skipped Started SubagentStart System The Updated Use ZDOTDIR a " +
	"above absolute access again all alone already an and another answer any are as at away be before " +
	"bell belong belongs bin bin/ bin/himem block bootout bootstrap bplist but can cannot change changed " +
	"changes checks chflags chmod claude closed codex command commands compact continues copy daemon " +
	"daemon.lock damaged delete desktop did disableAllHooks do doctor does done edit empty end ended " +
	"entry everything exec exit export failed fi file files finds folder for forbids from front get go " +
	"hard has have here-document himem himem's himem-doctor himem-line himem/bin/himem himem/path.zsh " +
	"history.json holds hook hooks if in included install installed installed.json intact into is it its " +
	"job jsontext kept know knows lacks last later launchctl launchd left let like line link links list " +
	"locked look looks made make makes may misses missing mode move need needs neither new newer no nor " +
	"not nothing now object of off ok old older on one ones opencode or out outside own part path " +
	"path.zsh place plist print process put queue raw read read-only reads record regular remove removed " +
	"removes restart return right root run running runs.jsonl same say session-env session-start sessions " +
	"sets settings.json several shell shim shims shows skip so something source sources sourcetrace start " +
	"starts state.json status still stopped subagent-start such sudo symbolic take takes terminal that " +
	"the them then there these this to tool tools turns twice two type uninstall unscheduled unsetopt " +
	"until use user valid volume waiting waits want was were what when whether which while whole with " +
	"without work working would writable write wrong wrote yet you your yourself zlogin zsh zshenv " +
	"~/.himem ~/.himem/bin/himem ~/.himem/path.zsh ~/.zshenv"

const himemPaths = "~/.himem ~/.himem/run ~/.himem/bin ~/.himem/queue ~/.himem/daemon.lock ~/.himem/bell " +
	"~/.himem/bin/himem ~/.himem/path.zsh ~/.himem/path ~/.himem/installed.json ~/.himem/state.json " +
	"~/.himem/history.json ~/.himem/runs.jsonl ~/.claude ~/.claude/settings.json ~/.codex ~/.codex/AGENTS.md " +
	"~/.codex/AGENTS.override.md ~/.zshenv ~/.zlogin ~/Library/LaunchAgents/dev.himem.plist dev.himem"

var doctorWords = set(strings.Fields(setupWords), strings.Fields(himemPaths), caller.Tools(), shimPaths())

func shimPaths() (paths []string) {
	for _, tool := range caller.Tools() {
		paths = append(paths, "~/.himem/bin/"+tool)
	}
	return paths
}

func set(lists ...[]string) map[string]bool {
	words := map[string]bool{}
	for _, word := range slices.Concat(lists...) {
		words[word] = true
	}
	return words
}
