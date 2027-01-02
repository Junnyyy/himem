# Test the daemon

Run `go test -race -count=1 ./internal/daemon` outside the command sandbox. It checks the event loop under the race detector and builds a separate executable without cgo for integration tests. Give each test its own queue, bell, label, and tools. To force a wait, seed a large estimate in history.

## Timing and recovery

- Use `Place` for queue order. A retry can have a newer `Submitted` time. Publish jobs and turns together before sending `run` so a restart preserves the reservation.
- A process loses its lock before kqueue reports its exit. Allow one second for the exit event before treating an unlocked caller as unscheduled. When exits arrive together, find each job by PID in `Recent`.
- Use `lab.cmd` to stop a command during startup. macOS can lose a `SIGKILL` during `exec`, so the helper retries.
- `TestCommands` stops processes after five minutes. Allow time to retry a server test. Settling takes at least a minute, and a sample over a second late disqualifies the run.

## Sampling and files

- Darwin doesn't reliably report a new FIFO reader to kqueue. The blocking writer wakes the loop through `EVFILT_USER`. Keep the daemon lock open across garbage collections.
- Short-lived children can disappear between samples. `Usage.Children` also includes CPU time counted while a child was alive. Subtract that time once.
- An agent can be above a new shell and process session. Use copies of the Go test binary for agent processes and verify their kernel names. Copied system shells can fail to launch on Apple silicon.
- A test that advances time must step to `server.next`. A sample more than a second later counts as missed.
- Send value copies to the bounded log channel. Compaction keeps 2,000 entries, with up to 63 more between compactions. The scheduler must never wait for disk writes to `runs.jsonl`. Only `recordLost` writes them directly, before the first decision, because the next `state.json` no longer names those jobs. It saves `history.json` first. Otherwise a crash in between would leave a run logged whose memory himem never learned. Durations use nanoseconds and memory uses bytes. Exclude `Incomplete` rows from calibration.
- Name temporary replacements `<destination>.himem-<digits>`, including private FIFOs, so uninstall recognizes them.
- When a sample is late, keep what it measured. CPU time used in the gap shows that a job is busy, and CPU time not used shows nothing. Four fixes that discarded the gap, held the old demand or added a time limit each made a busy build look idle or kept cores that were free. Test a change with gaps of uneven length, two gaps close together, work only during gaps, and an idle job.
