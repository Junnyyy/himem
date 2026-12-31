# Top

`himem top` shows a person who has the memory, what runs, and what waits, on a live screen.

## Sub-features

- `top-queue`: it shows running and waiting commands, and when each one starts.
- `top-live`: the screen follows the queue without a key.
- `top-help`: `?` and `h` open and close the help, and Escape closes it.
- `top-small`: a small window leaves things out instead of breaking lines.
- `top-leave`: `q` and Ctrl-C end it, and the terminal is as it was.
- `top-no-terminal`: without a terminal it says what to use instead.

## How to get to it (user POV)

- A person runs `~/.himem/bin/himem top` in a terminal.

## Driving it with the lab

Preconditions: a new lab.

- **Idle.** Run `$LAB top 100x24 'q'`. The first line says `Idle` or `The Mac is fine`. The last lines are `The terminal is as it was.` and `himem top ended, exit 0`.
- **Queue.** Run `$LAB start codex 'make hold'`, `$LAB start claude 'make quick-shown'`, then `$LAB top 100x24 '??h\x1bq'`. `Running` has `make hold`, and `Waiting` has `make quick-shown` with `starts in`. After the first `?` the screen is titled `What this shows`, and after the second one the queue is back. `h` opens the help again, and Escape closes it.
- **Ctrl-C.** Run `$LAB top 100x24 '\x03'`. It ends with exit 0, and the terminal is as it was.
- **Small.** Run `$LAB top 40x12 'q'`. No line is longer than 40 characters, and `make hold` is still there.
- **Live.** Run `($LAB top 100x24 'xxxxxxxxq' &); sleep 2; $LAB run person 'rm holding'; sleep 7`. The key `x` does nothing, so each one is a look at the screen about 0.7 s later. `make hold` is in the first screens and gone from the last ones. `make quick-shown` leaves `Waiting`, because it ran.
- **No terminal.** Run `$LAB run codex 'himem top'`. Stderr names `himem status`, and the exit is 1.
- **Proof.** Quote the screens of **Queue** and **Live** from `screens` in the evidence. After a change of colours, also follow `internal/top/AGENTS.md`, because `screens` leaves the colours out.

## Gotchas

- The first line says `Running commands may need N GB more than is free`, in yellow, while `make hold` runs. The lab causes that, not a fault.
- The lab draws each character one cell wide. For wide characters, such as Chinese, use a real terminal.
- `$LAB top` reports a control code that it does not know and exits with 1. If you added one to `internal/top`, teach it to `screen` in `tools/lab/top.go`.
- An arrow, such as `\x1b[A`, is one key. Escape and then `[` is therefore not possible.
- If the keys do not end `himem top`, the lab closes it and says so.
