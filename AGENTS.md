# Working on himem

In a new clone, run `go run ./tools/reports hooks` once. Before each commit, run `go run ./tools/check`. It checks dependencies, formatting, `go vet`, the release build, and tests with and without the race detector.

Update the [design](docs/design.md) in the same commit as a behavior change. For a user-visible change, update the [feature map](.claude/skills/verify/features/README.md) in that commit too. Follow the [lab guide](.claude/skills/verify/SKILL.md) to try the built CLI. Check the package's `AGENTS.md` for local constraints.

## Tester reports

A report can contain passwords. Never open a tester's file. Run `go run ./tools/reports add FILE` and read only the output of `go run ./tools/reports show NAME`.

- Never commit a report, a copy, or a test that requires one. Never use `--no-verify`.
- Include only totals in commit messages and pull requests. The [guard](.githooks/guard) checks file contents at commit, push, and CI time. It can't check those messages.
- Keep `# himem guard:` and its trailing space on the line after `#!/bin/sh`. [The hook installer](tools/reports/main.go) uses it to recognize hooks it can replace.
- When you regenerate the synthetic [report summary](internal/top/testdata/golden/report-summary.txt), add the output of `git hash-object internal/top/testdata/golden/report-summary.txt` to `golden_report_blob_ids` in the guard. Keep older IDs so the history check still passes.

## Code and tests

- Use names and structure to explain the code. Keep comments for external constraints and reasons the code can't express.
- Don't add a module. [The dependency test](deps_test.go) checks the full module graph.
- Register agents in `state.Agents` and wait reasons in `sched.Reasons`. Don't duplicate the lists. `TestReasonsAreComplete` checks the reasons.
- Check new agent-facing text against `words.Denial`. Codex can mistake a failure for a blocked command and run it again. Extend the relevant tests in `internal/daemon`, `internal/setup`, `internal/top`, or `tools/reports`.
- Show unknown values as unknown. Keep *uncalibrated* simulation inputs separate from measurements.
- Give tests their own machine data, clock, and directories through fixtures and `setup.Config`. Never use the real `~/.himem`, `~/.claude`, `~/.codex`, or zsh files. Use a unique `dev.himem.lab.` prefix for test jobs and remove them afterward.

## Installation and releases

- The installer on `main` reads output from the latest release. When you change a line prefix in `himem install` or `himem doctor`, make `install.sh` accept both versions. [Script tests](script_test.go) exercise only this checkout.
- Follow the [release guide](docs/release.md). Release only through the `release` workflow. Never push a tag. Jobs with credentials must never execute repository code.

When someone corrects you, fix the mistake and record the rule here. If the rule already exists without enforcement, add a check in the same change.
