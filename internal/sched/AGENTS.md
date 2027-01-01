# Changing the policy

`go test -v -run 'TestSimulation|TestAlternatives|TestOrders' ./internal/sched` prints what a change does to jobs per hour, waits, and time over RAM. `-short` skips it. The model is in `model_test.go`. It can compare policies, but its costs of commands and of swapping are assumptions, so it cannot prove a value right.

- Compare throughput only at equal time over RAM. Any change that hands out more room raises the jobs per hour.
- To try a constant that no `arm` can change, copy the package elsewhere and make it a variable there. Do not add variables to the package for tests.
- A job's start tag must not change once it is stamped, or quick commands push back a large one of the same session.
- `Decide` takes a snapshot by value, but the slice of jobs and all three maps in `Turns` still share their storage with the caller. When adding a reference to the snapshot, copy and compare it in `TestPropertiesOfRandomSnapshots`.
- Test turns also with commands that end before the first sample, with the next arrival in the same snapshot. An early version gave such a command its whole cost back, so one session could keep all others waiting.
- In a simulation, count the waits of commands that still run at the end.
- Small jobs hold no more than one lane only as far as rule 3 starts them. Rule 1 can start more, and those count against the room.
- An idle small job must still count toward the limits of rule 3. If it did not, small jobs could pass the head one after the other, go idle, and then wake up together and need more memory than the Mac has. A small job that had passed the head could also hold the head back.
- Keep the memory limit in `simulateAll`. The simulation raises the garbage collection target to 50 times the live heap. Without the limit, these tests took up to 9 GB on an 18-core Mac.
- Each simulated Mac reuses the slice of jobs for its next snapshot. An arm that needs the jobs after it returns must copy them.
