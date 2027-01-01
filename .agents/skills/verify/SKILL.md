---
name: verify
description: Test the himem CLI, shims, launchd daemon, and dashboard in an isolated home. Use to verify changes or reproduce problems with queues, agent paths, installation, status, top, or reports.
---

# Verify himem

Run the checkout in a lab with its own home and launchd job. Never test against your installed `~/.himem`. Run lab commands outside the command sandbox so they can reach launchd.

## Start a lab

1. Choose a unique `NAME` of up to 31 lowercase letters, digits, and hyphens. Start with a letter or digit. The name `evidence` is reserved. From the repository root, run `go run ./tools/lab up NAME`.
2. Look for `The lab is ready.` Save the printed `LAB` and evidence paths. If another lab has the name, choose a new name.
3. Set `LAB=~/Library/Caches/himem-lab/NAME/lab` in each new shell. Run `$LAB check` before testing and after unexpected results.

`check` compares the installed binary with a fresh build, checks the launchd job, and runs `himem doctor`. After a code change, take the lab down and create a new one. Commits and Markdown edits alone don't change the build.

## Run a check

Choose a [feature](features/README.md). Use a new lab for each feature because himem learns from earlier commands.

| Command | Result |
|---|---|
| `$LAB run AGENT 'COMMAND'` | Waits for completion and prints stdout, stderr, and the exit status. |
| `$LAB start AGENT 'COMMAND'` | Prints the first three seconds of output and a run number. The command can keep running. |
| `$LAB wait RUN` | Waits for that run number and prints the full result. |
| `$LAB top 100x24 '?q'` | Opens the dashboard in a terminal of the given size and captures each screen. |

Read `--- exit N` for the command's status. The lab can exit successfully even if the command fails.

Use `claude`, `codex`, `opencode`, or `person` for `AGENT`. Agents find `himem` by name. A person uses `~/.himem/bin/himem`. Each run starts a new session in the lab's `~/project`. To share a session, put multiple commands in one string, such as `'make quick-a & make quick-b & wait'`.

The lab provides three Makefile targets.

- `make hold` runs until you remove `holding`. The lab sets its estimate to twice the Mac's RAM without allocating that memory.
- `make quick-ANY` prints `quick-ANY ran`.
- `make fail-ANY` writes to stderr and exits through `make` with status 2.

To form a queue, start `make hold`, then start a target with a new name. A target that himem has learned is small can skip the wait. So can a new target in a folder where at least three targets ran and all were small. `~/project` isn't such a folder, because `hold` counts as large there. The first `hold` can keep other jobs waiting for several minutes. Later runs can release the queue sooner.

## Check the evidence

`up` and `down` print the evidence path under `~/Library/Caches/himem-lab/evidence/`. While the lab exists, `~/Library/Caches/himem-lab/NAME/evidence` links to it. Each numbered directory records one run.

| Files | Contents |
|---|---|
| `agent`, `command`, `process` | Agent, command, PID, and process start time |
| `stdout`, `stderr`, `exit`, `took` | Output, status or `signal N`, and elapsed time |
| `session-text`, `claude-env` | Claude Code hook output and environment changes |
| `screens`, `screens.ansi` | Dashboard text and raw terminal output |

Show the action and the resulting state. For a wait, capture the notice, `himem status` during the wait, and the final exit code. Verify side effects independently. For example, after uninstall, check both Git and launchd.

Don't edit the lab's `~/.himem` to manufacture a result. Report unexpected behavior without changing the test to make it pass. Never commit evidence. Quote only what proves the result. For tester reports, [use totals only](../../../AGENTS.md#tester-reports).

## Take down the lab

Run `$LAB down` even after a failed check. It stops remaining commands, uninstalls himem, and removes the lab. The evidence directory and `down.txt` remain.

- If `up` was interrupted, run `down` if the lab command exists. Remove only labs you created.
- If a process left its group, `down` identifies it before uninstalling. Confirm it belongs to your lab, stop it, and retry `down`. No new run can start once uninstall begins.

## Limits

The lab reproduces shell and hook behavior with sample settings. It can't show how a model interprets a message, how a user's dotfiles behave, or how the Mac responds to real heat or memory pressure. The lab includes shims for `make`, `swift`, and `xcodebuild`. Run `go test ./internal/caller ./internal/daemon` for other tool rules.
