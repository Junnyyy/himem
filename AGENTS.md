# Working on himem

`docs/design.md` says what himem does and why. Change it in the same commit as the behavior. Folders with their own `AGENTS.md` hold what their tests cannot tell you.

To try a change in a real himem, follow `.claude/skills/verify/SKILL.md`. When you change what a user sees, change the feature map of that skill in the same commit.

Before you commit, run `go run ./tools/check`. It takes about 90 s. In a new clone, first run `go run ./tools/reports hooks` once.

CI splits that command between `race` and `full`. Keep the required check named `test`. GitHub accepts a skipped job as a passing check, so `test` must run even when either job fails and require both to succeed.

| Rule | What enforces it |
|---|---|
| Never commit a tester's report, a copy of one, or a test that needs one. Do not use `--no-verify`. | `.githooks/guard`, before a commit, before a push, and in CI |
| Do not open a tester's report, because it can hold a password. Run `go run ./tools/reports add FILE`, and read what `go run ./tools/reports show NAME` prints. | Nothing |
| Put only totals from a report in a commit message or a pull request. | Nothing. The guard does not read them. |
| Do not add a module. | `deps_test.go` |
| Format the code, and keep `go vet` and all tests free of failures. | `go run ./tools/check`, also in CI |
| Text that an agent can read must not match `words.Denial`. Codex takes those phrases for a sandbox denial and runs the command again. | Tests in `internal/daemon`, `internal/setup`, `internal/top`, and `tools/reports` for the texts that they list. Add a new text to them. |
| Add an agent to `state.Agents` and a wait reason to `sched.Reasons`. Do not list them again elsewhere. | `TestReasonsAreComplete` for the reasons |
| Give a test the Mac, the time, and the folders that it needs. Do not let it read those of its host. | CI, which runs on another model of Mac |
| Never test against the real `~/.himem`, `~/.claude`, `~/.codex`, or zsh files. Every command takes its folders from `setup.Config`. A test that needs launchd uses a label that starts with `dev.himem.lab.` and removes it. | Nothing |
| `install.sh` comes from `main` but runs the himem of the latest release, and it reads what `himem install` and `himem doctor` print. When you change the start of such a line, make `install.sh` read both the old line and the new one. | `script_test.go`, for the himem of this checkout. Nothing for the latest release. |
| Release only with the `release` workflow, as `docs/release.md` says. Do not push a tag. In that workflow, a job that has a credential runs no code of this repository. | A ruleset for the tag, after the setup in `docs/release.md`. Nothing for the jobs. |
| Say that a value is unknown when himem did not record it. Do not print its zero. | Tests of `internal/top` and `tools/reports` for the values that they list |
| Explain code with names and structure. Write a comment only for a rule that comes from outside this repository, such as one of macOS, git, or Go, or for a reason that the code cannot show. | Nothing |
| Values marked *uncalibrated* in the design come from a simulation. Do not describe them as measured. | Nothing |

The installer tests give each case its own home, HTTPS server and process group. Keep the process groups separate because one stand-in sends TERM to its whole group. In `tools/reports`, set the Git environment in `TestMain`. Go forbids `t.Setenv` in parallel tests, even when each has its own repository and remote.

When someone corrects you, fix the mistake and add its rule here. If the rule is here already and nothing enforces it, add a check in the same change.
