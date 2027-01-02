# How himem works

A build can compile for minutes before the linker allocates most of its memory. If four builds start together, each can look small until all four reach that step. himem reserves memory before a command starts. Once the command runs, himem can't reclaim that memory without disrupting the build.

## From the shell to the tool

When an agent runs `cargo test`, the shell finds a link named `cargo` in `~/.himem/bin`. That link starts himem as a *shim*, a program that waits for a turn and then replaces itself with the real tool. The process ID stays the same. The agent gets the tool's output, signals, and exit status.

One daemon decides when commands can start. A helper inside a restricted agent shell can't always read memory pressure or a child's exit status. Without the exit status, a build that fails after two seconds can look like a successful build that needs little memory.

The shim can take a read lock and read a named pipe even in environments that block sockets and writes to the home directory. It asks `launchd` to start the daemon on demand. The daemon exits after five minutes without jobs. If the daemon can't answer, the shim runs the tool without scheduling it.

### Protocol, version 1

The [shim](../internal/caller/wait.go) and the [daemon](../internal/daemon/server.go) communicate through files under `~/.himem`.

1. The shim takes a shared `fcntl` lock on one byte of `queue`. Its offset is `pid << 44 | project`. The lock length identifies the protocol version. The [project ID](../internal/caller/project.go) comes from the common Git directory and the relative path within the worktree. Outside a repository it comes from the working directory. The shim resolves Git paths. The daemon never opens a path supplied by a caller.
2. The shim opens the `bell` pipe for reading. If `daemon.lock` is free, it calls `launchctl kickstart`. The daemon finds the waiting processes by their locks and reads command details from the kernel.
3. The daemon writes `ok 1` to a private pipe before renaming it to `run/<pid>`. The shim waits up to three seconds for a pipe with that greeting already available. An empty pipe left by a dead daemon can't satisfy that check.
4. The daemon sends `say <text>` for the shim to print on stderr. This lets a new daemon update notices for an older shim. While the shim waits, the daemon repeats the greeting after 30 seconds of silence. The line `run` lets the shim start the tool. Its lock disappears at `exec`.

If the pipe closes, the shim reconnects up to three times. After 90 seconds of silence, or if it can't connect, it runs the command unscheduled. The daemon can still count a process it sees running this way, but reserves no extra memory for it.

### Crashes, cancellation, and child processes

A PID can refer to a different process after a restart. The daemon checks both PID and process start time when it restores jobs and session turns from `state.json`. A waiting shim reconnects with its original place. If someone cancels a queued command, a retry in the same folder can reclaim that place for ten minutes.

The daemon [publishes its decision](../internal/daemon/queue.go) before sending `run`. A crash between those steps leaves a reservation for the replacement daemon. If the disk is full, the command still starts, but a restart can lose the reservation.

A child of a running job starts immediately. Queuing it behind its own parent could leave both waiting forever. If a script exits while a background build still works, the reservation follows the build. Idle helpers lose it after a short grace period. A child that starts between the last sample and its parent's exit can escape observation. After a restart, only jobs with a live original process keep their reservations.

When a launch stalls while opening a file, a macOS process table query can wait for that launch. The daemon [lists children](../internal/mac/trees.go) by parent PID and checks their user and start time. It then checks the children of launchd for processes that it already knew, because launchd adopts a process when its parent ends. This lets the queue keep moving while an unrelated launch waits for a file.

The kernel can still delay a read of a particular process later in `exec`. A job, a child, or an ancestor the daemon checks for the session can still hold up scheduling. The separate app scan in `status` and `top` can wait on any process it inspects.

A daemon that starts after a crash [logs the other jobs as lost](../internal/daemon/log.go). `state.json` holds what himem knew when it last looked, so the log entry has the wait, the estimate, the highest memory, and the run time up to then. The exit status is unknown. If the original process ended while himem still watched its children, its exit status is lost too.

The daemon writes these entries before it replaces `state.json`. If it stops in between, the next daemon finds the same jobs again and skips those that `runs.jsonl` already holds. It compares the process ID and the time of submission. If it can't write the log or the history, it starts anyway and that evidence is lost. This is the only time the daemon waits for `runs.jsonl`. With 2,000 entries it took about 50 ms on a busy Mac with 18 cores.

himem compares the last update with `kern.boottime` to tell whether the Mac restarted in between. A crash, a power failure, and a normal restart look the same. macOS [moves that time](https://github.com/apple-oss-distributions/xnu/blob/xnu-12377.121.6/osfmk/kern/clock.c#L767) when someone sets the clock. If the clock jumps ahead by more than the time the Mac had been running, himem reports a restart that didn't happen.

himem replaces `state.json` without `fsync`, because that would make each scheduling decision wait for the disk. After a power failure or a kernel panic the file can therefore be older than the last update, empty, or damaged. An older file can name commands that had already ended, and can miss the newest ones. From an empty or damaged file himem logs nothing. The report then shows only when the Mac last started.

## Admission

[Decide](../internal/sched/decide.go) runs when a command arrives or exits and when the daemon samples the Mac. It works from one snapshot. Memory already in use by apps and commands outside the queue reduces the space available for new work.

```
floor = max(1 GiB, RAM / 16)
room  = free memory - floor - sum of outstanding claims
```

The [free memory estimate](../internal/mac/machine.go) includes free, speculative, and purgeable pages. At normal pressure it also includes half the remaining file cache. The floor leaves room for macOS. A *claim* covers memory a running job expects to use beyond its current footprint.

The cache share stands in for memory that macOS can recover without swapping. macOS [tries to keep a minimum file cache](https://github.com/apple-oss-distributions/xnu/blob/xnu-12377.121.6/osfmk/vm/vm_pageout.c#L2695) and prefers to compress inactive memory when the cache is smaller. Once free pages run out, the estimate therefore falls by less than a job allocates. In one trial on a 48 GB Mac, a program took 3.5 GiB while the estimate fell by 0.6 GiB, without swapping. The estimate can't show how close macOS is to a warning. When a warning begins, half of the minimum cache is about 9% of the memory that isn't wired. The floor offsets most of it.

1. **Fits.** Start the first job if its estimate fits in the available memory and CPU capacity, unless the Mac is hot or short of memory.
2. **Alone or settled.** If no job [justifies a wait](#what-a-running-job-holds), start the first job regardless of size or pressure. A single build can exceed available RAM. This includes the case where apps use the memory and none of himem's jobs run.
3. **Small.** A job that needs at most one core can skip the queue if its full peak fits in the small-job allowance. Clean runs of its own or of [its family](#a-new-command-of-a-small-family) show that peak. The allowance totals `RAM / 64` and two cores. Idle jobs count because they can wake together. The first job can use that capacity too, so small jobs can't keep it waiting. While a job that outgrew the allowance may still grow, no other job can skip the queue this way.
4. **Early.** A job farther back can pass a blocked job if it fits at its full 30-day peak and meets a [time limit](#passing-the-head).

### Which session goes next?

A session includes the outermost agent and its subagents. Treating each subagent as a separate session would reward splitting a build into many requests.

himem uses [start-time fair queueing](https://ccr.sigcomm.org/archive/1996/conf/goyal.pdf) adapted for [concurrent jobs](https://www.cs.unc.edu/~jasleen/papers/sigmetrics04.pdf). The [larger share](https://people.csail.mit.edu/matei/papers/2012/sigcomm_drfq.pdf) of memory or CPU sets the cost. A session that submits ten builds pays for all ten.

```
cost      = max(memory / (RAM - floor), cores / core limit) * run time
start tag = max(queue clock at arrival, session finish tag)
```

An unknown duration counts as 20 seconds for this calculation. The lowest start tag goes first. Arrival order breaks ties. Each session's first waiting job gets a fixed tag. A later test that finishes early can't push the same session's large build back. After an hour, waiting jobs take precedence over all newer arrivals.

When a job starts, [Turns](../internal/sched/turns.go) adds the expected cost to the session's finish tag. As the job runs, the daemon charges for actual use. It returns unused credit when the job ends or stops making progress. An idle server therefore costs its session no further time.

The queue clock advances to the tag of each job that starts at the front. An idle session can't accumulate credit. When no job waits or makes progress, the clock and tags reset.

### Passing the head

The first waiting job is the head. A job behind it can start early if it fits at its full peak and meets either condition.

- With at least two past runs, the longest of the last five plus 25% fits before the head's predicted start.
- Its longest recent run took less than ten seconds and fits the head's remaining delay budget. Each pass deducts that duration. The initial budget is 30 seconds or a quarter of the head's usual duration, whichever is longer.

Unknown durations don't qualify. The forecast averages the remaining times of past runs that lasted longer than the current run has so far. If none lasted longer, the end time is unknown.

### What a running job holds

A job's [claim](../internal/sched/load.go) starts at its estimated peak minus its current footprint, with a minimum of zero. When a job exceeds the estimate, himem uses the larger of its full historical estimate and 120% of its observed peak.

A job *settles* once it has run for twice its usual duration and its peak has stopped growing by 5% at a time. The peak must stay within that range for a minute below one core or five minutes at higher demand. The longer interval allows for a late link step. The claim then falls to zero over a minute.

The daemon measures progress over 15 seconds. It counts a job as active if it uses or waits for at least a tenth of a core. Disk activity of at least 1 MB per second also counts. A job that stops making progress loses its claim. This lets the second command in a blocked pipeline start. A build waiting for CPU time still counts as active.

For the first 15 seconds, himem uses estimated CPU demand. After that it uses observed demand. Tools such as Docker hand work to processes outside the job's tree. While they run, himem keeps the estimate and counts the job as active.

A busy Mac can keep the daemon from sampling, and a new daemon has no samples. Neither shows that a job is idle. CPU time that a job used during the gap shows that it was busy. CPU time that it didn't use shows nothing, because the whole Mac may have been stuck. So himem measures demand over the last 15 seconds and again over the last 15 seconds that it watched, and uses the higher figure.

After a restart or a sample at least five seconds late, himem also counts each running job as active for 15 seconds. During that time demand can rise but doesn't fall below its last measurement. If another sample is that late and the job has made no progress since, himem counts the second gap as time it watched. Otherwise, a Mac that keeps sampling late would never find out that a job is idle. The cost is that a busy build can look idle when the whole Mac is stuck twice in a row. Time that himem didn't watch, such as a Mac's sleep, doesn't count toward a flat peak either.

Jobs within the small-job allowance can't block the head. Neither can a settled job with no claim and less than one core of demand. After ten minutes of waiting, the head also stops waiting for other settled jobs. A busy job whose peak is still growing can block it longer.

Low CPU use proves little when memory is tight. A job that waits for macOS to read its pages back from swap can use as little CPU as an idle one. Its peak stays flat too, because a job that waits can't grow. If himem started another command beside it, that command would take more memory and could slow both. So while memory is short or less than the floor is free, a job can't settle in its first five minutes. The job keeps its claim and blocks the head, even if it looks idle or light. This applies only to a job that has held more than `RAM / 64`. Waiting for a smaller job would free too little.

After those five minutes, an idle server or a pipeline that waits for the queued command stops blocking the head. In the [simulation](#what-the-simulation-says), ten minutes cut time over RAM by another 15% across 25 workloads, almost all of it in five of them. But some agents stop any command after ten minutes, so a pipeline that waits for its own queued command would never finish. The limit is *uncalibrated*.

### What a command is expected to need

[History](../internal/sched/history.go) groups commands by project, tool, and arguments. Git worktrees share two records for a command, one for first runs in a folder and one for repeats. Even a failed first build may have compiled the whole project. Each record also counts the other's peak. One incremental build then can't hide the cost of rebuilding after a rebase, and a large rebuild counts for new commands too.

The [estimates](../internal/sched/estimate.go) below are *uncalibrated*. They come from simulations and haven't been tested on a 16 GB MacBook Air. A 16 GB Mac with ten cores gives an unknown command an estimate of 3 GiB and 7.5 cores.

| History | Memory estimate |
|---|---|
| No usable history | The smaller of 4 GiB and three sixteenths of RAM. CPU demand starts at three quarters of the cores. |
| Earlier runs of this command | Use the higher of two values. Compare the highest peak in the last five clean runs with 75% of the 30-day peak. |
| New arguments, a clean run in the same family | Use the family's 30-day peak if it fits the unknown estimate. Otherwise use the highest recent peak if it exceeds that estimate. If only older runs were large, use the unknown estimate for both memory and CPU. |

In the rebuild simulation, lowering the share of the 30-day peak from 75% to 50% increased time over RAM from 4 to 52 seconds per hour. Using the full peak cut throughput by 5.8% across workloads. A job can pass the head only if its full peak fits.

himem adds no margin to the initial peak estimate. In the simulation, multiplying it by `1 + 1/(2n)` after `n` recorded runs cut throughput by 8.5% on average without reducing time over RAM.

A family groups a tool and its subcommand or script within a project. For `go run`, the program matters too. A rare large test would otherwise make every new test in the family wait for its peak. When a run ends, himem updates estimates for waiting commands.

One clean run of two seconds or more is enough for a family's estimate. A shorter one, such as `make clean` or a build with nothing to do, says little about the next command. Trusting it could start six heavy builds together. After a shorter run, himem waits for the family's third clean run. In the simulation, ignoring every family until its third clean run cut throughput by 1.1% across 16 workloads. It didn't measurably reduce time over RAM in any of them over 384 seeds. Until the third run, a job that outgrows its estimate claims at least as much as an unknown command.

himem doesn't guess from other projects. With 8 GB of apps and [a new project every 20 minutes](#what-the-simulation-says), limiting an unknown command to the 30-day peak of its tool finished 5% more commands but raised time over RAM by 14% over 192 seeds. Lowering the unknown estimate from 3 to 1.5 GiB more than doubled it.

A clean run normally exits with status zero. The following cases need different treatment.

- **Failed builds.** A failure can raise an estimate but can't lower it. With no clean history, a failure must last at least 30 seconds to count. A short failure may have done no work.
- **Missing samples.** After a daemon restart, a missed sample or a final sample that is too old, a run counts like a failed one. macOS keeps each process's highest footprint, so the run can still raise an estimate. A [lost command](#crashes-cancellation-and-child-processes) can also raise one, so that himem remembers a command that filled the memory before a crash. It teaches no duration, and the next run in its folder still counts as a first run. Its memory counts from the last look, so it expires 30 days after that. A clean run too short to sample counts as `RAM / 64`.
- **Servers.** A settled `next start` that ends on `SIGHUP`, `SIGINT`, or `SIGTERM` teaches himem its memory use. Its stop time tells us nothing about how long another server will run. himem learns no duration, family cost, or external memory use from it. A development server can compile much later, and an npm script can run anything, so a stopped run of either counts as a failure.
- **Work in another process.** A drop in free memory beyond the growth of tracked processes can reflect work in Docker. himem uses the smallest unexplained drop in the last three runs so that opening an app once has little effect. The extra allowance can't raise the estimate above the unknown command's memory allowance. Each comparison uses the same file cache calculation even when pressure changes.

The daemon prunes old records after 30 days and keeps about 2,000. Every update rewrites `history.json`, so a longer history costs memory as well as disk space.

#### A new command of a small family

himem learns a linter's memory use from its family. After three clean small runs of the family, a run on a new file can use the small-job allowance too. In the [simulation](#what-the-simulation-says), this cut the average wait of such commands from 47 to 18 seconds with 8 GB of apps and from 88 to 31 seconds with 11 GB. Time over RAM barely changed, from 442 to 450 seconds per hour with 11 GB.

A family can be wrong. In a project where `make lint` and `make format` are small, the first `make build` looks small too. Other new targets are then likely to be wrong in the same way, so himem closes the allowance when one job outgrows it. If the job has no runs of its own, himem closes the allowance early, as soon as 120% of the job's peak exceeds it. In the test below, waiting for the peak itself added 52 seconds per hour over RAM with 8 GB of apps and 100 with 11 GB. If the job has runs of its own, only its real peak counts. A server always closes the allowance early, because himem doesn't learn its run time. The allowance opens again when that job ends or [settles](#what-a-running-job-holds). The large run then keeps the family out of the allowance for 30 days.

The simulation tests this with ten agents whose targets stay small until a rebase, then need 4 GB each. With 8 GB of apps, time over RAM was 306 seconds per hour when only a command's own runs counted and 336 with the family. Leaving the allowance open gave 1,330. With 11 GB the figures were 368, 460 and 1,904. Trusting the family has a cost here. Over 384 seeds it added 64 seconds per hour with 8 GB and 75 with 11 GB, with standard errors of 21 and 34. To repeat the comparison, run `go test -count=1 -v -run 'TestANewCommandOfASmallFamily$' ./internal/sched`.

### Pressure, heat, and priority

The core limit of 1.5 times the number of cores and the swap thresholds are *uncalibrated*.

- The pressure level follows the compressor's share of memory that isn't wired. In the [macOS 26 kernel source](https://github.com/apple-oss-distributions/xnu/blob/xnu-12377.121.6/osfmk/vm/vm_pageout.c#L10747), a warning begins at 50% and clears below 40%. macOS starts swapping for space at 60%, and critical pressure begins at 66%. At a warning, macOS meets new demand by compressing more, so himem stops counting the file cache as free.
- Critical pressure means memory is short. A warning counts only after macOS writes at least 256 MiB to swap in 20 seconds. The threshold drops to 128 MiB until swapping subsides. After a longer gap between samples, himem uses the average rate since the last one. Normal pressure resets the count, since macOS can swap in the background.
- Thermal levels `trapping` and `sleeping` count as hot. Neither occurred in the original measurements. A fanless Mac can sustain `heavy` under [load](https://github.com/uliano/maccorespeed) at a lower clock speed. Stopping new work at that level could leave short commands waiting indefinitely.

Scheduled commands run at utility priority through `taskpolicy -c utility`. macOS can give foreground apps CPU time first, but priority can't prevent memory pressure. Existing build services and Docker's virtual machine keep their own priority. Pausing a command wouldn't release its memory and could cause tests to time out. himem leaves build flags such as `-j` alone.

## What agents see

The [README](../README.md#watch-the-queue) shows a queue notice. After a second, the daemon reports a wait and its cause. It sends reminders at 30 seconds, one minute, two minutes, and every two minutes after that. A position can change as sessions take turns. The start time is an estimate and can be unknown.

The shim writes notices to stderr. Once the tool takes over, run `himem status` to check its progress. The [messages](../internal/daemon/text.go) and [wait reasons](../internal/words/words.go) avoid phrases that make Codex retry a failed command.

- A merged pipe or socket carries only tool output. An extra line could break `jq` or replace a line requested by `head`. A shared regular file can still carry notices. If the tool itself can't start, the shim reports the error even in a pipe.
- A start notice can wait one second for space on stderr. Each write gets up to half a second to finish. A full or closed stream can therefore hide a notice. A cancelled shim never waits for space to report cancellation.
- A signal that stops a waiting shim gives exit status 128 plus the signal number. An ignored `SIGHUP` or `SIGINT` stays ignored.

### Status and the dashboard

`himem status --json` exposes a [versioned document](../internal/top/json.go) independent of the daemon's state format. Times use RFC 3339, durations use seconds, and `null` means unknown. Lists are always arrays. Consumers should accept new fields and reasons. A change in a field's meaning requires a new version.

If the last update is over 90 seconds old, `current` is false and `machine` is null. The lists describe the last snapshot. A job in that snapshot may already have ended. A null `exit` with a start time means himem missed the exit. A null start time means the command never ran.

The [dashboard](../assets/top.svg) shows which commands are making progress, why others are waiting, and what could free enough memory for them to start. The bar separates what agents use now from what they may still need. **Reserved** includes the floor for macOS. **Free** is the room left for new commands. Labels and patterns carry the same information with `NO_COLOR` set.

"Quit an app" is no help without a name. While a command waits for apps to free memory, or because macOS reports that memory is short, `status` and the dashboard name the three apps of this user that hold the most. No other wait shows them. The `status` or `top` process takes the reading when a person or an agent asks, and the dashboard repeats it every five seconds. The daemon does no extra work.

- A process counts under the app of its [responsible process](../internal/mac/apps.go), as macOS attributes it. This includes helpers and the services that launchd starts for an app, such as web page processes, which the path of the executable alone would miss. It also includes what was started from the app, so a terminal's figure includes the agents in it. The function is private to macOS. Without it, each process counts under its own path.
- A figure is the sum of physical footprints, which Activity Monitor shows per process. It can exceed the app's share of the memory in use, because a footprint counts compressed memory at full size. A virtual machine counts under the app responsible for it.
- The commands that himem runs and their children are left out, because they are listed already. So are programs outside an app bundle, such as a server started from a shell, and the parts of macOS under `/System/Library`. The list is therefore not all the memory that agents can't use.
- himem reads only this user's processes. If some can't be read, the text says that others may hold more. If most processes can't be read, as in a sandbox, there is no list and no error.
- `status` is also what agents read, so it says that only the person at the Mac should quit an app.
- App names are private. They aren't in `state.json`, the logs, `himem report`, or `status --json`. That document is the daemon's state for scripts, which tend to store it, and no script needs the names to follow the queue.

## What happens to a report

`himem report` writes diagnostics to stdout even if installation checks fail. The daemon records about 2,000 recent commands in `runs.jsonl`, independently of the history used for scheduling. A busy disk can cost a log entry without delaying a start. A command that never reached the daemon leaves no entry.

Each entry keeps the last reason for a wait, the reason for the start, and the room himem saw when it decided. Comparing that room with the estimate separates a command that fit from one that started because waiting would not have helped. Entries from older versions lack the last two, so the summary counts their start reasons as unknown.

An entry names the session by the number and start time of its process. Without it, nobody can tell whether a command waited behind its own session or another one.

An entry also keeps the [compressor's share](#pressure-heat-and-priority) of memory that isn't wired, at the start and at its highest. Free memory can't show how close macOS is to a warning, and the pressure level shows only that the warning came. himem [computes the share](../internal/mac/machine.go) from the counts that `vm_stat` prints. It doesn't affect scheduling, so `himem status --json` leaves it out.

An entry also lists the elapsed time and the CPU time at which the command's memory had grown by half again, and at its last growth of 5%. himem merges smaller steps, so the entry of a long run stays small. These steps show whether a command peaks at the same point in each run, and whether its memory climbs or jumps. himem doesn't use them to schedule.

An entry also has the process ID of the command. An entry with `Lost` stands for a command that himem [didn't see end](#crashes-cancellation-and-child-processes). It holds the time of the last look and the time the Mac last started. `Stopped` in such an entry means that the command was still waiting. The summary lists these commands under the time of that last look. It says whether the Mac restarted afterwards or himem wasn't running. They don't count as failures, as cancellations, as below estimate, or in the median run time.

The daemon starts only with the next heavy command. If you run `himem report` before that, the report finds the lost commands in `state.json` itself. It lists them as the daemon would and leaves them out of `STATE`. While a daemon runs, the report leaves a command that ended to the daemon, unless the Mac restarted since the last update.

The summary separates cancellations, duplicate submissions, and signals that commonly stop servers from failures. A command counts as far below estimate if it used less than half its estimate and at least 1 GiB less. The report flags cases where other processes could explain the difference. An incomplete observation can't establish that a job used less than expected.

The [beta guide](../BETA.md#send-feedback) lists what testers share. A plain command argument can contain a password. Maintainers use `go run ./tools/reports add FILE` without opening the original. The tool leaves the original intact and saves a filtered copy under `~/himem-reports`.

- The [filter](../tools/reports/scrub.go) keeps numbers and known words. It replaces other words with consistent labels such as `word3`. The filter splits command words only at spaces and colons. It treats a hyphenated password as one word even if part of it is a tool name.
- Text fields without a rule stay empty. All timestamps use one fixed offset before the tool removes the time zone. Durations stay correct across daylight saving changes.
- `go run ./tools/reports show NAME` lists failed checks and the five longest waits alongside concurrent work. Add a time such as `"29 Dec 15:00"` to see commands within 15 minutes of it. `ELSEWHERE` is the largest fall in free memory that the growth of himem's own commands can't explain. A dash means unknown, usually because the version that logged the run didn't record that value. `lost` under `EXIT` marks a command that himem didn't see end.
- `go run ./tools/reports show NAME hours` prints totals for each hour and for each version of himem that logged a command. A tester can update himem in the middle of a report, so check which version logged a wait. The view also lists each run of 20 minutes or more with the number of commands that waited meanwhile. It names no command.
- `go run ./tools/reports show NAME replay` prints [totals of a replay](#replaying-a-report).

Even the filtered copy describes a tester's day. The [Git guard](../.githooks/guard) checks the proposed tree before a commit and the history before a push. CI checks pushed history again. The guard can miss fragments, UTF-16 text, commit messages, and pull request descriptions. Use [only totals](../AGENTS.md#tester-reports) in commit messages and pull requests.

### Replaying a report

A [replay](../tools/reports/replay.go) starts a report's commands again in simulated time with the real `Decide`, `Expect`, and session turns. It puts the logged waits beside those of the current code, no limit, and one command at a time. To judge a change, compare the output before and after it.

- **Arrivals.** An agent submits a command after an earlier one ends. Each command follows the one of its session that had ended last. Logs of older versions have no session, so there each kind of agent counts as one. Replaying at the logged times instead would let waiting commands pile up that the agent would never have submitted together.
- **Estimates.** The filter leaves only the first words of a command, but each logged estimate repeats the exact run times of the command's last runs. Those times tell apart commands that share their first words. The history starts empty and learns as commands end. All projects share one history for each family, so a replay can know more about a command in a new project than himem did. It can't test a guess from other projects.
- **Lost commands.** A command that ran when himem last looked runs for as long as himem saw it and teaches the replay nothing. One that waited is left out.
- **Memory of apps.** At each logged start, free memory plus what running commands held gives the memory that commands could use. The lowest free memory of each run corrects this between starts. Under a warning, free memory leaves out the file cache and stops falling, so such a reading can only lower the result.
- **Memory of a command.** If the log says [when memory grew](#what-happens-to-a-report), the replay holds each step until the next one. That can be a third too low just before a step. Older versions logged only the peak. For those runs, one table assumes even growth over half of the run and the other a late jump, as in a link step. A change should win in both.
- **Memory held back in vain.** One row adds up the part of each claim that the command never used while another one waited. It measures what a better estimate or an earlier release could free. Memory used in Docker counts as unused. Dropping every claim would bring it to zero, so read it beside the overlap rows.

The replay can compare the waits of two policies. It can't show that a change is safe. A log says little about apps between starts, a command that starts into swap would run longer than it does here, and demand counts as over RAM only after macOS would already warn. A thinner margin therefore looks free. Use the overlap rows to reject a policy that runs too much at once, and the [simulation](#what-the-simulation-says) for time over RAM.

## Getting into the path

himem changes how the shell finds tools. Rewriting the command itself would change what the agent's permission rules evaluate.

- **Claude Code.** A `SessionStart` hook adds `~/.himem/bin` to `PATH` through `$CLAUDE_ENV_FILE`. That hook and `SubagentStart` explain queue messages.
- **Codex and OpenCode.** Noninteractive zsh sessions load `path.zsh` from `.zshenv`. Login shells repeat the step in `.zlogin` because macOS can reorder `PATH` between those files. With a separate `ZDOTDIR`, install also updates an existing `~/.zshenv` for agents started from the Dock. Codex gets the queue instructions in its `AGENTS.md`.

The [tool rules](../internal/caller/tools.go) distinguish heavy commands from queries such as `cargo --version` and `make -n`. Invoking a tool by path bypasses its shim. A shell that resets `PATH`, a Codex command in Bash, or a launcher such as `xcrun` can bypass it too.

There are small differences at launch. A scheduled tool normally sees its path as `argv[0]`. The Go runtime reopens closed standard streams on `/dev/null`, handles most ignored signals, and keeps the first value of a duplicate environment variable. Diagnostic settings such as `GODEBUG=inittrace=1` also affect the shim.

### Editing settings

Install, repair, and upgrade use the same [edit record](../internal/setup/record.go). For each file, install removes the previous entry, saves the record, then writes the new entry. It updates agent settings last. A stopped install can resume without undoing edits the user made in the meantime.

`~/.himem/installed.json` stores the original and edited bytes of each file with mode `0600`. The record can contain secrets. A version, checksum, and launchd entry distinguish a valid record from a damaged one.

- Uninstall restores untouched files byte for byte and deletes files himem created if they contain nothing else.
- After a user edit, uninstall removes only the recorded lines or hook groups it can identify once. Ambiguous entries, changed hooks, and lines that now belong to a preceding zsh command stay in place. Uninstall lists anything the user needs to remove.
- A temporary obstacle such as a locked file keeps the record available for a retry. Without a usable record, uninstall leaves external files alone. A matching name alone can't prove that himem created a file outside `~/.himem`.
- If the queue, bell, or daemon lock needs replacement, install stops the daemon first. Otherwise the daemon and new shims could open different files under the same names.

To replace a file, himem exchanges it with the new file in one step. To delete a file, it moves the file to an unused name beside it. Before discarding the previous file, himem checks its identity and contents. If an editor saved a change after the last check, himem restores the save and stops. If another save or an error prevents recovery, it names both files. When creating a file, himem stops if another file has appeared.

An interrupted run can leave `<name>.himem-<digits>` beside the original. This file can hold himem's new text, the previous file, or the only copy of a recent save. Check it before deleting it. Install and uninstall name these files outside `~/.himem` and leave them alone.

When naming an invalid settings file or a recovery copy, himem quotes the path for zsh if the filename could make an agent mistake the message for a blocked command. The quoted path still names the same file.

The installer assumes nobody deliberately swaps directories during an edit. On macOS, `go run ./tools/checksaves` tries an atomic editor save at each watched operation on a temporary Claude settings file. It checks the saved value after install, upgrade, and uninstall, including when setup stops.

### The install script

[install.sh](../install.sh) runs only after the shell reaches the last line. An interrupted download of the script can't start the installation. The script rejects symlinks at `~/.himem`, `bin`, and the executable. A link could change which directory himem treats as home.

If the installed version differs from the latest release or can't run, the script downloads the archive and checks it against that release's `checksums.txt`. This catches corruption. Verifying who built the binary requires a [separate attestation check](../README.md#install-or-update).

Even with the current version installed, the script runs `himem install` and `himem doctor`. This repairs missing shims and adds newly installed tools. The script on `main` parses stdout from the latest release, so changes to output prefixes must work across versions. It prints `Ready` only after the checks pass and at least one agent finds the shims.

### What CI checks

`go run ./tools/check` runs both sets of checks in order on a developer's Mac. The `ci` workflow starts them together on two Macs. The `race` job checks the modules and formatting, runs vet, builds without cgo and runs the short tests with the race detector. It also runs `govulncheck`. The `full` job runs all tests, including the scheduler simulation and the minute that a live server needs to settle.

The required `test` check reads the two results and passes only if both jobs succeeded. It needs no checkout or permissions. The separate `guard` check still reads the entire history.

### How a release is made

The [release workflow](../.github/workflows/release.yml) builds the same commit on macOS and Linux. Both use the Go version in `go.mod`. The packaging job checks the binary against each build's checksum. Passing those checksums as job outputs lets the next job check a downloaded artifact independently of its contents. Both builds still rely on the same Go toolchain.

The [repository settings](release.md#set-up-the-repository-once) restrict tag creation to deploy keys. Only the `release` environment holds the write key. The tag job requires `main`, passing tests, a matching build, and approval. A branch run stops before tagging. Jobs with write credentials never execute repository code.

The publish job verifies the approved archive and attests to both the archive and the binary. It then compares the public assets with the approved checksums and verifies that the release is [immutable](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases).

These checks happen after publication. A draft can still change, and a release can appear between tagging and publication. A mismatch can therefore reach users before the workflow reports it. Even an immutable release can lose its latest designation. The install script follows that designation. An administrator can change the repository rules.

## What the simulation says

The [model](../internal/sched/model_test.go) simulates a 16 GB Mac with ten cores. It assumes costs for builds, swapping, and heat. Each of 12 workloads runs for two simulated hours with 48 seeds. The table shows hourly averages for three workloads. The two-command limit excludes development servers.

While the simulated Mac is over RAM, a job shows 2% of its CPU demand. It waits for pages that macOS wrote to disk, and himem can't tell that wait from idleness. The 2% is *uncalibrated*. A process blocked on page faults from a file measured 0.10 to 0.13 cores for its one thread, and a fault can take longer on a Mac that is swapping. Without the [five-minute rule](#what-a-running-job-holds), the stalls raise himem's time over RAM in the second workload from 431 to 747 seconds per hour and cut its commands from 155 to 147.

| Workload | Per hour | No limit | Two at a time | himem |
|---|---|---:|---:|---:|
| Apps use 8 GB, idle servers | Commands finished | 56 | 275 | 221 |
| | Seconds over RAM | 3,345 | 75 | 0 |
| Apps use 11 GB, idle servers | Commands finished | 23 | 189 | 155 |
| | Seconds over RAM | 3,583 | 1,820 | 431 |
| Burst of subagents, half heavy | Commands finished | 31 | 165 | 176 |
| | Seconds over RAM | 3,194 | 3 | 1 |

The fixed limit finishes more commands in eight of the twelve workloads. Reserving for a peak can leave memory unused and lengthen waits. But with 11 GB already in use and idle servers, two commands at a time exceed RAM for half the hour. Even one build can exceed the remaining memory.

Projects stay the same in these workloads, so himem soon knows them. Four more workloads send every agent to a new project each 20 minutes. Peaks differ between projects by a factor with a log-normal spread of 0.5, which is *uncalibrated*. If the same script needed the same memory in every project, any guess from another project would look right.

A second set of workloads has longer runs and tests how long a [claim](#what-a-running-job-holds) should last.

- **Peaks near the end.** Some builds need most of their memory after eight minutes. With 11 GB of apps, letting a busy job settle after three minutes without growth instead of five raises time over RAM from 325 to 455 seconds per hour. A bundler on one core shows why a job must also outlast twice its usual duration. Without that condition, time over RAM rises from 46 to 132 seconds.
- **Peaks near the start.** A test command sometimes builds for a minute before it runs tests for three. A run with little to build keeps the claim for a build that never comes, because it ends before twice its usual duration. himem finishes 69 commands per hour. It would finish 88 if it knew each run's peak.

[Run the simulations](../internal/sched/AGENTS.md) to compare scheduling policies. The test of session order uses eight seeds. For ten simultaneous builds, taking turns cuts the other sessions' 95th percentile wait from 310 to 122 seconds. The session that submitted the builds waits longer, from 552 to 742 seconds at the same percentile.

## Targets

The original measurements used a MacBook Pro with an M5 Pro, 18 cores, 48 GB of RAM, and macOS 27.2. Apps and a development server were open. The first three rows give the range over three runs.

| On the Mac | Target | Observed |
|---|---|---|
| Added time for a scheduled command with no wait, median of 300 | At most 10 ms | 3.8 to 3.9 ms |
| Added time for a query such as `cargo --version`, median of 300 | At most 6 ms | 2.1 ms |
| Daemon with ten commands | At most 0.3% of one core and 20 MiB | 0.06% to 0.07% and 12 MiB |
| Daemon with 2,000 synthetic history entries | At most 20 MiB | 17 MiB |
| Idle daemon | Exit after five minutes | 301 seconds |

The daemon lists the children of each process in a job with a separate call, and each call scans all processes on the Mac. With one job of 300 processes it used 0.33% of a core, and with 500 processes 0.65% to 0.82%. A new command then started 42 to 48 ms later. The Mac was busy during these measurements. Jobs of that size miss the targets.

To repeat the first three checks on a quiet Mac, run `HIMEM_TARGETS=1 go test -count=1 -v -run TestTargets ./internal/daemon`.

The simulation has two separate targets.

- **Memory.** Stay within RAM at least 99% of the time for commands with history. Counting first runs too, himem missed the target in both workloads with 11 GB of apps. It stayed within RAM about 88% of the time in each.
- **Waits.** During a burst, keep other sessions' 95th percentile wait at or below 60% of their wait in arrival order. The simulations gave 29% to 54%. The original target used the median, which was zero under both policies. The percentile target came after that first simulation.

The measurements don't cover a fanless Mac, a 16 GB Mac, real memory exhaustion, or sustained heat. Tests use stand-ins for Docker, Bazel, Gradle, and Maven builds.
