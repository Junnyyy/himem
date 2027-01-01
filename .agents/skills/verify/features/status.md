# Status

Compare `himem status` with `himem status --json` while commands wait, run, and finish.

## Sub-features

- `status-idle` checks an empty queue.
- `status-queue` checks positions, reasons, and expected starts.
- `status-running` checks progress and resource use.
- `status-finished` checks exit codes, waits, and durations.
- `status-json` checks the command order and session IDs.
- `status-apps` checks that the largest apps are named only while apps or short memory hold a command back.

## How to get to it (user POV)

Agents run `himem status` or `himem status --json`. In your own terminal use `~/.himem/bin/himem status`.

## Driving it with the lab

1. Run `$LAB run codex 'himem status'`. Expect `Now: nothing is waiting or running.` After 90 seconds without an update, the message changes to `Now: himem knows of nothing waiting or running.`
2. Run `$LAB start codex 'make hold'`, then `$LAB start claude 'make quick-listed --silent'`, then `$LAB start codex 'make fail-listed'`.
3. Run `$LAB run codex 'himem status'`. Under `WAITING`, check for Claude Code's `make quick-listed` at position 1 of 2 and Codex's `make fail-listed` at position 2 of 2. Both need a reason and an `Expected start` line. The second estimate can say `not known yet`. Look for `make hold` and `Making progress` under `RUNNING`. The output must omit `--silent`.
4. Run `$LAB run codex 'himem status --json'`. Expect `current` to be true, both waiting commands in the same order with reason `memory`, and `make hold` with progress `working`. All three `session` values should differ.
5. Run `$LAB run person '~/.himem/bin/himem status'`. Check for the same three commands.
6. Run `$LAB run person 'rm holding'`, then `$LAB wait RUN` for each run.
7. Run `$LAB run codex 'himem status; himem status --json'`. Compare `FINISHED` with `recent`. Expect exit 2 for `make fail-listed` and 0 for the other two. Both `waiting` and `running` should be empty arrays.

## Gotchas

- A lab can't make a command wait for apps without real memory pressure. Check that steps 1 and 3 print no `Your apps` line. `go run ./internal/top/testdata/look status crowded` shows the line, with an example queue and this Mac's real apps. Replace their names before you quote them.
- `make hold` takes a few seconds to show progress.
- `up` leaves earlier entries for `make hold` and `make quick-first` in `FINISHED`.
- If step 1 shows an old snapshot, run `$LAB run codex 'himem status --json'` before step 2. Expect `current` to be false, `machine` to be null, and both job lists to be empty. Starting `make hold` refreshes the snapshot.
