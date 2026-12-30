# Checking the daemon

- Run the live tests outside the command sandbox. `go test -race -count=1 ./internal/daemon` exercises the event loop in the test process and builds a separate cgo-free executable for the command journeys. Each journey has its own queue, bell, label and tools. To force a queue, seed a large estimate in history instead of allocating memory.
- Every caller opens the bell for reading. A Darwin FIFO does not reliably give a kqueue event for a new reader. A blocking writer open wakes the loop through EVFILT_USER. The raw daemon lock must outlive the loop, including garbage collection.
- Turns go by `Place`, not by `Submitted`: a command that rings again keeps the place it had. Decide can return jobs in another order. A decision is final once it is made. `step` publishes jobs and turns in one replacement, then writes `run`, then writes history, so a daemon that dies in between has already recorded the start.
- A process that dies loses its `fcntl` lock before kqueue reports the exit, and for a moment it can still be read. An open lock is therefore no proof that a command started unscheduled. `scan` gives it one second.
- Two exits can arrive in one batch and end in any order. Look for a finished job by its pid, never by its position in `Recent`.
- A short-lived child is gone before the next sample. Its processor time is only in what its parent has collected (`Usage.Children`), and that total also holds children that were counted while they lived.
- The caller's ancestor can be above a new shell and a new process session. The live shell test uses copies of the Go test binary for agent processes and checks their kernel names. A copied system shell may fail to launch on Apple silicon.
- Keep calibration separate from decisions. The writer accepts value copies through a bounded channel. It keeps 2,000 rows after compaction, with up to 63 extra between compactions. Run durations and waits are nanoseconds and memory is bytes. Rows with Incomplete set span a missed sample or daemon restart and do not train the model.
- For the installer to recognise an interrupted replacement, append `.himem-<digits>` to the destination name, including private FIFOs.
- `TestCommands` stops each command after two minutes. himem learns from a stopped server only after the server has settled, which takes at least one minute.
