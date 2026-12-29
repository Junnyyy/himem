# Changing the policy

`go test -v -run 'TestSimulation|TestAlternatives|TestOrders' ./internal/sched` prints what a change does to jobs per hour, waits, and time over RAM. `-short` skips it. The model is in `model_test.go`. It can compare policies, but its costs of commands and of swapping are assumptions, so it cannot prove a value right.

- Compare throughput only at equal time over RAM. Any change that hands out more room raises the jobs per hour.
- To try a constant that no `arm` can change, copy the package elsewhere and make it a variable there. Do not add variables to the package for tests.
- A job's start tag must not change once it is stamped, and its session's finish tag must not rest on the job's own tag. The first lets quick commands push back a large one of the same session, and the second loses the refund for a job that ended early.
- Fair turns keep every wait finite for a fixed set of sessions. An endless row of new sessions that fill the Mac by themselves can starve a waiting job, because each gets the clock as its tag and the clock then stands still.
- Small jobs hold no more than one lane only as far as rule 3 starts them. Rule 1 can start more, and those count against the room.
