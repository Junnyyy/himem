# Checking the daemon

- Run the live tests outside the command sandbox. `go test -race -count=1 ./internal/daemon` exercises the event loop in the test process and builds a separate cgo-free executable for the command journeys. Each journey has its own queue, bell, label and tools. To force a queue, seed a large estimate in history instead of allocating memory.
- Every caller opens the bell for reading. A Darwin FIFO does not reliably give a kqueue event for a new reader. A blocking writer open wakes the loop through EVFILT_USER. The raw daemon lock must outlive the loop, including garbage collection.
- Keep jobs in submission order for Turns.Observe. Decide can return them in another order. Charge each grant by PID after the FIFO write succeeds and before setting Started. Publish Turns in the same replacement as Jobs.
- The caller's ancestor can be above a new shell and a new process session. The live shell test uses copies of the Go test binary for agent processes and checks their kernel names. A copied system shell may fail to launch on Apple silicon.
- Keep calibration separate from decisions. The writer accepts value copies through a bounded channel. It keeps 2,000 rows after compaction, with up to 63 extra between compactions. Run durations and waits are nanoseconds and memory is bytes. Rows with Incomplete set span a missed sample or daemon restart and do not train the model.
- For the installer to recognise an interrupted replacement, append `.himem-<digits>` to the destination name, including private FIFOs.
