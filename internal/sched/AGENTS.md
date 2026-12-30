# Changing the policy

`go test -v -run 'TestSimulation|TestAlternatives|TestOrders' ./internal/sched` prints what a change does to jobs per hour, waits, and time over RAM. `-short` skips it. The model is in `model_test.go`. It can compare policies, but its costs of commands and of swapping are assumptions, so it cannot prove a value right.

- Compare throughput only at equal time over RAM. Any change that hands out more room raises the jobs per hour.
- To try a constant that no `arm` can change, copy the package elsewhere and make it a variable there. Do not add variables to the package for tests.
- A job's start tag must not change once it is stamped, or quick commands push back a large one of the same session.
- Test turns also with commands that end before the first sample, with the next arrival in the same snapshot. An early version gave such a command its whole cost back, so one session could keep all others waiting.
- In a simulation, count the waits of commands that still run at the end.
- Small jobs hold no more than one lane only as far as rule 3 starts them. Rule 1 can start more, and those count against the room.
- An idle small job keeps its place in the small lane. If it left, small jobs could pass the head one after the other, go idle, and wake up together over memory. One that had passed the head could also hold it back.
