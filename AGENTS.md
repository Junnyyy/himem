# Working on himem

In a new clone, run `go run ./tools/reports hooks` once. Before each commit, run `go run ./tools/check`. It checks dependencies, formatting, `go vet`, the release build, and tests with and without the race detector.

CI splits that command between `race` and `full`. Keep the required check named `test`. GitHub accepts a skipped job as a passing check, so `test` must run even when either job fails and require both to succeed.

Update the [design](docs/design.md) in the same commit as a behavior change. For a user-visible change, update the [feature map](.agents/skills/verify/features/README.md) in that commit too. Follow the [lab guide](.agents/skills/verify/SKILL.md) to try the built CLI. Check the package's `AGENTS.md` for local constraints.

Keep project skills in `.agents/skills`, where Codex lists them. Claude Code lists only `.claude/skills`, which links there.

## Tester reports

A report can contain passwords. Never open a tester's file. Run `go run ./tools/reports add FILE` and read only the output of `go run ./tools/reports show NAME`. Add `hours` to compare hours and himem versions, or `replay` to try the current scheduling on its commands.

- Never commit a report, a copy, or a test that requires one. Never use `--no-verify`.
- Include only totals in commit messages and pull requests. The [guard](.githooks/guard) scans files before commits, before pushes, and in CI. It can't check what you open or write in a message.
- Keep `# himem guard:` and its trailing space on the line after `#!/bin/sh`. [The hook installer](tools/reports/main.go) uses it to recognize hooks it can replace.
- When you regenerate the synthetic [report summary](internal/top/testdata/golden/report-summary.txt), add the output of `git hash-object internal/top/testdata/golden/report-summary.txt` to `golden_report_blob_ids` in the guard. Keep older IDs so the history check still passes.

## Code and tests

- Don't add a module. [The dependency test](deps_test.go) checks the full module graph.
- Register agents in `state.Agents` and wait reasons in `sched.Reasons`. Don't duplicate the lists. `TestReasonsAreComplete` checks the reasons.
- Check new agent-facing text against `words.Denial`. Codex can mistake a failure for a blocked command and run it again. Extend the relevant tests in `internal/daemon`, `internal/setup`, `internal/top`, or `tools/reports`.
- Show missing values as unknown. Tests in `internal/top` and `tools/reports` cover only the fields they list.

The installer tests give each case its own home, HTTPS server and process group. Keep the process groups separate because one stand-in sends TERM to its whole group. In `tools/reports`, set the Git environment in `TestMain`. Go forbids `t.Setenv` in parallel tests, even when each has its own repository and remote.

## Check by hand

- Use names and structure to explain the code. Keep comments for external constraints and reasons the code can't express.
- Distinguish *uncalibrated* simulation inputs from measurements.
- Give tests their own machine data, clock, and directories through fixtures and `setup.Config`. Never use the real `~/.himem`, `~/.claude`, `~/.codex`, or zsh files. Give each launchd job a unique label starting with `dev.himem.lab.` and remove it afterward.

## Installation and releases

- The installer on `main` reads output from the latest release. When you change a line prefix in `himem install` or `himem doctor`, make `install.sh` accept both versions. [Script tests](script_test.go) exercise only this checkout.
- Release only through the `release` workflow. Never push a tag. The [tag ruleset](docs/release.md#set-up-the-repository-once) limits who can create tags. Check by hand that jobs with credentials never execute repository code.

When someone corrects you, fix the mistake and record the rule here. If the rule already exists without enforcement, add a check in the same change.
