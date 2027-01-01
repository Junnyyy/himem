# Change the scheduling policy

Run the [simulations](../../docs/design.md#what-the-simulation-says) without `-short`.

```sh
go test -count=1 -v -run 'TestSimulation|TestAlternatives|TestOrders|TestARareLargeTest|TestOneRunOfAFamily|TestANewCommandOfASmallFamily' ./internal/sched
```

Compare throughput at equal time over RAM. A policy that allows more memory can finish more commands at the cost of more swapping. The [model](model_test.go) assumes command costs and swap penalties. It can't calibrate them.

To check a change against a tester's workload, save a replay before the change and compare it afterwards. It prints only totals. Read [what it can't show](../../docs/design.md#replaying-a-report) first.

```sh
go run ./tools/reports show NAME replay > "$TMPDIR/before"
go run ./tools/reports show NAME replay | diff -y -W 240 "$TMPDIR/before" -
```

- Before you release a claim because earlier runs had peaked by now, check in the `Growth` of a tester's runs that peak times repeat. A prototype ruled out an earlier run once a job had run 1.5 times as long as that run took to peak. It finished 13% more commands per hour in the long tests workload, and the twelve main workloads barely changed. Nothing has measured yet how much peak times vary. CPU time was a worse clock, because tests after a build use fewer cores.
- Count the waits of commands still running when the simulation ends.
- If an `arm` can't vary a constant, experiment in a copy of the package. Keep test switches out of the production code.
- Judge a change to what himem guesses without history in `newProjects` too. In the other workloads, unknown commands soon run out. Keep `sizeSpread` above zero, or a guess from another project looks free.
- A difference in time over RAM below about 10 seconds per hour can be noise at 48 seeds. Compare the same seeds and compute the standard error of the difference before you believe it.
- Keep the memory limit in `simulateAll`. It raises the garbage collection target to 50 times the live heap. Without the limit, the tests used up to 9 GB on an 18-core Mac.
- Keep `stalledShare` low enough that a job with one core drops below a tenth of a core. At 0.1 or more, the model no longer shows commands starting beside a stalled job.
- Before you let short jobs go before long ones, read the last order in `TestOrders`. It knows every run time in advance and bounds what order alone can gain. A prototype without that knowledge let a shorter job pass the first one of its own session, for up to the [delay budget](../../docs/design.md#passing-the-head), and counted an unknown run time as 20 seconds. In the four workloads with bursts over 48 seeds, the mean wait fell from 94 to 84 seconds. Jobs over a minute waited 13 seconds longer, and the longest wait of a simulated Mac grew by 139 seconds on average. Without the guess for unknown run times, half of the gain was gone. Passing other sessions too made jobs over a minute wait 174 instead of 150 seconds across the twelve workloads.
- Keep a job's start tag fixed. Otherwise short jobs from the same session can push a large build back indefinitely.
- `Decide` takes a snapshot by value, but the slice of jobs and all three maps in `Turns` still share their storage with the caller. When adding a reference to the snapshot, copy and compare it in `TestPropertiesOfRandomSnapshots`.
- Test a command that ends before the first sample while another arrives in that snapshot. Refunding its full cost would let one session run for free.
- The 12 workloads have no small family with new arguments, so they don't show a change in who may skip the queue. `TestANewCommandOfASmallFamily` does. Its second pair of workloads shows the damage when a family is wrong. Compare those two seed by seed, even if every test passes. Closing the allowance about a second later passed and still added up to 100 seconds per hour over RAM.
- The [small-job allowance](../../docs/design.md#admission) limits jobs that skip the queue. Other jobs still consume room. Count idle jobs against the allowance because they can wake together.
- Each simulated Mac reuses the slice of jobs for its next snapshot. An arm that needs the jobs after it returns must copy them.
