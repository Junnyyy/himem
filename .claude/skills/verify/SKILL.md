---
name: verify
description: Drive a real himem (the CLI, its shims, its launchd daemon, and the himem top screen) in an isolated home folder, and capture proof of what it does. Use to try a change to himem the way an agent or a person meets it, to reproduce a report about queued commands, install, uninstall, doctor, status, top, or report, and before you say that a change works.
---

# Verify himem

`tools/lab` builds the himem of this checkout and installs it in a lab. A lab is a home folder of its own, with its own launchd job, `dev.himem.lab.NAME`. You run commands in it the way Claude Code, Codex, OpenCode, or a person does.

Never try a change with `~/.himem/bin/himem` outside a lab. Your own commands go through that himem.

Run everything here outside the command sandbox, because the lab talks to launchd.

## Launch

From the root of the checkout, with a name that no other agent would choose:

```sh
go run ./tools/lab up NAME
```

It takes a few seconds. The lab is ready when the output ends with `The lab is ready.`, the path `LAB`, and the folder with the evidence. If a step fails, `up` removes the lab again and exits with 1. If another lab has the name, `up` changes nothing.

Shell variables do not last between your tool calls, so begin each one with:

```sh
LAB=~/Library/Caches/himem-lab/NAME/lab
```

Make a new lab for each feature file. himem learns from every command, so a journey changes the result of the next one in the same lab. Labs do not share a queue, so several can exist at once. They do share the memory and the processor of the Mac with your own work.

## Doctor

```sh
$LAB check
```

Run it before the first drive after you edited code, and whenever something surprises you. It checks three things: the installed himem is the one that this checkout builds, launchd starts it, and `himem doctor` passes in the lab. If one of them is wrong, `check` names it and exits with 1.

After you edit the code of himem, `check` fails, because the lab still has the old himem. Take the lab down and make a new one. A commit or a change to a document does not make `check` fail.

## Drive

| Command | Use it to |
|---|---|
| `$LAB run AGENT 'COMMAND'` | run a command to its end. It prints stdout, stderr, and the exit code |
| `$LAB start AGENT 'COMMAND'` | start a command that waits or keeps running. It returns after 3 s and prints the output until then |
| `$LAB wait RUN` | wait for a started command, by the number that `start` printed |
| `$LAB top 100x24 '?q'` | open `himem top`, press each key, and print the screen before and after it |

`AGENT` is `claude`, `codex`, `opencode`, or `person`. Each `run` or `start` is a session of its own. For several commands of one session, put them in one `COMMAND`, such as `'make quick-a & make quick-b & wait'`.

`run` and `start` exit with 0 even when the command fails. Read the line `--- exit N`.

An agent finds `himem` in its path. A person does not, so a person types `~/.himem/bin/himem`.

A command starts in `~/project`, whose Makefile has these targets. `make` is the one that comes with macOS.

| Target | What it does |
|---|---|
| `make hold` | works until someone runs `rm holding`. himem believes that it needs twice the memory of the Mac, so it makes others wait |
| `make quick-ANY` | prints `quick-ANY ran` |
| `make fail-ANY` | prints a line to stderr. `make` then exits with 2 |

To form a queue, start `make hold`, then start a target with a name that this lab has not run before. If himem knows from an earlier run that a command is small, the command does not wait.

The first `make hold` of a lab holds the others back for several minutes, and a later one for about two minutes.

Then open [the feature map](features/README.md) and follow the file of the feature that you changed.

## Evidence

Each run is a numbered folder under `~/Library/Caches/himem-lab/evidence/NAME-TIME/`. `up` and `down` print the full path, and `~/Library/Caches/himem-lab/NAME/evidence` links to it while the lab exists.

| File | Holds |
|---|---|
| `agent`, `command` | who ran what |
| `stdout`, `stderr`, `exit`, `took` | how it went |
| `session-text`, `claude-env` | for `claude`, what the session hook said and what it put in the path |
| `screens`, `screens.ansi` | for `top`, the screens as text, and the bytes with the colours |
| `process` | the number and the start time of the process that acted as the agent |

`down.txt`, beside the numbered folders, holds what the last uninstall said. If a signal ended a run, `exit` holds `signal N`. That includes the signal that `down` sends.

A proof has to meet these rules:

- Show the action and the state after it. For a queue, that is the notice, `himem status` while the command waits, and the exit code at the end.
- Check each side effect in a second way. After `himem uninstall`, use `git status` in the home folder and `launchctl print`, not only the output of `uninstall`.
- Do not write into `~/.himem` of a lab to get the state that you want. `up` does that once, for `make hold`.
- If a journey does not end as the map says, report that. Do not change the journey until it passes.

Never commit evidence. It describes this Mac, and the guard refuses some of it. In a pull request, quote the few lines that prove the point.

## Cleanup

```sh
$LAB down
```

It stops the commands that still run, runs `himem uninstall`, and removes the lab. The evidence stays. You can run `down` at any time, even after an `up` that was killed. If it fails, correct what it names and repeat it. If `up` was killed so early that `LAB` does not exist, there is no lab to remove.

If one of your commands started a process that left its process group, `down` prints the number of that process and exits with 1. Your other commands are stopped by then, but himem still works in the lab. End the process, then repeat `down`. Once `down` has begun to uninstall himem, nothing more can run in the lab.

Take down only your own labs. `ls ~/Library/Caches/himem-lab` shows what exists besides `evidence`.

## What a lab cannot show

- **A real agent.** The lab starts the shell and the session hook as Claude Code and Codex do. It does not show what a model does with the text, or that a new version of an agent still starts its shell in that way.
- **The person's own dotfiles.** The lab has short ones.
- **Real shortage of memory, and heat.** `make hold` only claims memory.
- **Tools that are not part of macOS.** A lab has shims for `make`, `swift`, and `xcodebuild`. `go test ./internal/caller ./internal/daemon` covers the rules for the others.
