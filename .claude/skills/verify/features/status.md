# Status

`himem status` tells an agent what runs, what waits and why, and what ended. `himem status --json` tells a program the same.

## Sub-features

- `status-idle`: it says that nothing waits or runs.
- `status-queue`: it lists waiting commands in the order of the queue, with reason, position, and expected start.
- `status-running`: it says whether a running command makes progress, and what it uses.
- `status-finished`: it lists the exit code, the wait, and the run time of recent commands.
- `status-json`: the JSON has the same commands in the same order.

## How to get to it (user POV)

- An agent runs `himem status`. The notices of a waiting command name it.
- A person runs `~/.himem/bin/himem status`.
- A program runs `himem status --json`.

## Driving it with the lab

Preconditions: a new lab.

- **Idle.** Run `$LAB run codex 'himem status'`. It says `Now: nothing is waiting or running.`
- **Queue.** Run `$LAB start codex 'make hold'`, `$LAB start claude 'make quick-listed --silent'`, and `$LAB start codex 'make fail-listed'`.
- **Text.** Run `$LAB run codex 'himem status'`. `WAITING` has `make quick-listed` for Claude Code, without `--silent`, at `position 1 of 2`, and `make fail-listed` for Codex, at `position 2 of 2`. Each has a reason and a line `Expected start`. For the second one that line can say `not known yet`. `RUNNING` has `make hold` for Codex, `Making progress`.
- **JSON.** Run `$LAB run codex 'himem status --json'`. `current` is `true`. `waiting` has the same two commands in the same order, with the `reason` `memory`. `running` has `make hold` with the `progress` `working`. All three have different values of `session`.
- **Person.** Run `$LAB run person '~/.himem/bin/himem status'`. It lists the same commands as **Text**.
- **Release.** Run `$LAB run person 'rm holding'`, then `$LAB wait RUN` for the three runs.
- **Proof.** Run `$LAB run codex 'himem status; himem status --json'`. The three commands are under `FINISHED` and in `recent`. `make fail-listed` has exit 2, and the others have 0. `waiting` and `running` are `[]`.

## Gotchas

- `make hold` says `Making progress` only after its first seconds.
- `up` ran `make hold` and `make quick-first`, so both are in `FINISHED` from the beginning.
- `current` becomes `false` when the daemon has had nothing to do for 90 s.
