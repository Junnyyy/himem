# Top

Check the live queue, keyboard controls, and terminal state after `himem top` exits.

## Sub-features

- `top-queue` shows running and waiting commands and expected start times.
- `top-live` refreshes the screen without a keypress.
- `top-help` toggles help with `?` and `h`. Escape closes it.
- `top-small` fits the available rows and columns.
- `top-apps` names the largest apps under the memory bar while apps or short memory hold a command back.
- `top-leave` restores the terminal on `q` and Ctrl-C.
- `top-no-terminal` suggests a command that works without a terminal.

## How to get to it (user POV)

Run `~/.himem/bin/himem top` in a terminal.

## Driving it with the lab

1. Run `$LAB top 100x24 'q'`. Expect `Idle` or `The Mac is fine`. The output should end with `The terminal is as it was.` and `himem top ended, exit 0`.
2. Run `$LAB start codex 'make hold'`, then `$LAB start claude 'make quick-shown'`.
3. Run `$LAB top 100x24 '??h\x1bq'`. Look for `make hold` under `Running` and `make quick-shown` with `starts in` under `Waiting`. The first `?` opens `What this shows`. The second returns to the queue. Check that `h` opens help and Escape closes it.
4. Run `$LAB top 100x24 '\x03'`. Expect exit 0 and a restored terminal.
5. Run `$LAB top 40x12 'q'`. Check that `make hold` still appears and each row fits in 40 columns.
6. Run `$LAB top 100x24 'xxxxxxxxq' & pid=$!; sleep 2; $LAB run person 'rm holding'; wait "$pid"`. Each `x` captures a screen about 0.7 seconds later without changing the view. Look for `make hold` and `make quick-shown` in the first frames and `Nothing is running or waiting.` in the last one. Run `$LAB wait RUN` for each command to confirm both ran.
7. Run `$LAB run codex 'himem top'`. Expect `himem status` on stderr and exit 1.

Quote the queue and live updates from `screens`. For colour changes, also follow the [dashboard checks](../../../../internal/top/AGENTS.md).

## Gotchas

- A lab can't show `top-apps`. Use `go run ./internal/top/testdata/look top crowded`, which reads this Mac's real apps. The line should change at most every five seconds.
- The lab's high estimate for `make hold` can trigger a yellow memory warning.
- The lab treats each character as one cell. Check wide characters in a real terminal.
- The lab treats `\x1b[A` as one arrow key. It closes the dashboard if the keys leave it open.
- An unknown terminal control code makes `$LAB top` exit 1. If you added a code, update `screen` in [the lab](../../../../tools/lab/top.go).
