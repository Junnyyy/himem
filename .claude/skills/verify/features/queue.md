# Queue

A heavy command of an agent starts at once when there is room. Otherwise it waits, says so on stderr, and starts by itself. It then behaves as it would without himem.

## Sub-features

- `queue-none`: a command that need not wait adds nothing to its output.
- `queue-wait`: a waiting command says why, when it is expected to start, and that it is safe to stop.
- `queue-start`: it starts when there is room, says so first, and keeps its own output and exit code.
- `queue-turns`: a session with one command does not wait behind all commands of a busy session.
- `queue-stop`: a command that is stopped while it waits never ran, and says so.
- `queue-pipe`: a command whose stderr goes into a pipe with its stdout stays silent.
- `queue-crash`: waiting commands survive the death of the daemon.

## How to get to it (user POV)

- An agent runs a heavy command, such as `make`, `cargo test`, or `npm run build`. There is nothing to call first.

## Driving it with the lab

Preconditions: a new lab.

- **No wait.** Run `$LAB run codex 'make quick-free'`. Stdout is `quick-free ran`, there is no stderr, and the exit is 0.
- **Fill the Mac.** Run `$LAB start codex 'make hold'`. It is `not ended yet`, without a notice.
- **Wait.** Run `$LAB start codex 'make fail-one & make quick-two & make quick-three & wait'`. Stderr has `NOT STARTED YET` three times, each with a position, a reason, and `Expected start`.
- **Turns.** Run `$LAB start claude 'make quick-other'`. It says `position 2 of 4`, although it came last.
- **Silent pipe.** Run `$LAB start codex 'make quick-piped 2>&1 | cat'`. It shows no output. `$LAB run person '~/.himem/bin/himem status'` lists `make quick-piped` under `WAITING`.
- **Stop.** Run `$LAB run codex 'make quick-stopped & sleep 2; kill $!; wait $!; echo "status $?"'`. Stdout is `status 143`, without `quick-stopped ran`. Stderr says ``stopped while still queued. `make quick-stopped` never started``.
- **Time limit.** Run `$LAB run codex 'perl -e "alarm 2; exec @ARGV" make quick-limit; echo "status $?"'`. It ends in the same way, with `status 142`.
- **Crash.** Run `$LAB run person 'job=gui/$(id -u)/dev.himem.lab.NAME; launchctl print $job | grep "pid ="; launchctl kill SIGKILL $job; sleep 3; launchctl print $job | grep "pid ="; ~/.himem/bin/himem status'`. The two process numbers differ, so launchd started a new daemon. All five commands still wait, and `make hold` still runs.
- **Start.** Run `$LAB run person 'rm holding'`, then `$LAB wait RUN` for each started run. Stderr has a line with `starting` for each command that gave a notice, before its own output. Each `ran` line is there once, and `make fail-one` printed `fail-one went wrong`. The silent pipe holds only `quick-piped ran`. The run with three commands ends with 0, because `wait` hides their exit codes.
- **Proof.** Run `$LAB run person '~/.himem/bin/himem status'`. `FINISHED` lists each command of this journey once, with the time that it waited. `make fail-one` has `exit 2`, and the two that you stopped have `never ran`. A second `make hold` and `make quick-first` are from `up`.

## Gotchas

- After a crash, each waiting command prints its first notice again.
- Sometimes one waiting command starts at once after the crash and says `without scheduling`. That is a known fault of himem, not of the lab. `ring` in `internal/caller/wait.go` does not repeat an `open` that macOS interrupts. When you fix that, delete this line.
- `make` turns the exit code 23 of the recipe into its own 2.
- The expected start is about 10 minutes away, because `up` taught himem that `make hold` takes that long.
- If memory is short on the Mac, `make quick-free` prints a line that says so. That is correct, and `queue-none` cannot be shown then.
