# Queue

A queued command reports its wait on stderr, starts automatically, and returns the tool's exit status.

## Sub-features

- `queue-none` checks output with no wait.
- `queue-small` checks that a new command of a small family skips the queue.
- `queue-wait` checks the position, reason, expected start, and cancellation advice.
- `queue-start` checks the start notice, output, and exit status.
- `queue-turns` checks how sessions share the queue.
- `queue-stop` checks cancellation before launch.
- `queue-pipe` checks a merged stdout and stderr pipe.
- `queue-crash` checks recovery after the daemon exits.
- `queue-launch` checks that a command gets its turn while an unrelated launch waits for a file.
- `queue-stall` checks that a new command runs without scheduling when the daemon stops answering.

## How to get to it (user POV)

Run a heavy command such as `make`, `cargo test`, or `npm run build` in an agent session.

## Driving it with the lab

1. Run `$LAB run codex 'make quick-free'`. Expect `quick-free ran`, empty stderr, and exit 0.
2. Run `$LAB run codex 'mkdir ~/small && cp Makefile ~/small && cd ~/small && make quick-a && make quick-b && make quick-c'`. Expect three `ran` lines. This teaches himem that targets in `~/small` are small.
3. Run `$LAB start codex 'make hold'`. Expect `not ended yet` without a notice.
4. Run `$LAB run claude 'cd ~/small && make quick-new'`. Expect `quick-new ran` and empty stderr, although `make hold` still runs.
5. Run `$LAB start codex 'make fail-one & make quick-two & make quick-three & wait'`. Expect three `NOT STARTED YET` notices, each with a position, a reason, and `Expected start`.
6. Run `$LAB start claude 'make quick-other'`. The last arrival should get `position 2 of 4`.
7. Run `$LAB start codex 'make quick-piped 2>&1 | cat'`. Expect no command output. Run `$LAB run person '~/.himem/bin/himem status'` and find `make quick-piped` under `WAITING`.
8. Run `$LAB run codex 'make quick-stopped & sleep 2; kill $!; wait $!; echo "status $?"'`. Expect `status 143` and `stopped while still queued`. There should be no `quick-stopped ran` line.
9. Run `$LAB run codex 'perl -e "alarm 2; exec @ARGV" make quick-limit; echo "status $?"'`. Expect the same cancellation notice and `status 142`.
10. Substitute your lab name for `NAME` before running `$LAB run person 'job=gui/$(id -u)/dev.himem.lab.NAME; launchctl print $job | grep "pid ="; launchctl kill SIGKILL $job; sleep 3; launchctl print $job | grep "pid ="; ~/.himem/bin/himem status'`. Expect a different daemon PID, five waiting commands, and `make hold` still running.
11. Run `$LAB run person 'rm holding'`, then `$LAB wait RUN` for each started run. Each command that gave a notice should print `starting` before its own output. Check for one `ran` line per successful target and one `fail-one went wrong`. The pipe should contain only `quick-piped ran`.
12. Run `$LAB run person '~/.himem/bin/himem status'`. Check each command's row under `FINISHED`. Expect `exit 2` for `make fail-one` and `never ran` for both `make quick-stopped` and `make quick-limit`.

The lab has no command to pause a launch or the daemon. Run `go test -count=1 -run 'TestCommands/(unrelated_launch|stopped_daemon)$' ./internal/daemon` for `queue-launch` and `queue-stall`. Each test starts its own daemon. The first command should wait and then start with a notice. The second should run once with a `without scheduling` notice.

## Gotchas

- If the Mac is short of memory, the first step can print a warning. Report `queue-none` as unverified in that case.
- `up` ran `make hold` and `make quick-first` and set the duration estimate for `hold` to ten minutes.
- After a daemon restart, waiting commands repeat their first notice.
- The failed recipe exits with 23. `make` returns 2, and the final `wait` in the three-command run returns 0.
