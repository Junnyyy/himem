# How himem works

himem starts the heavy commands of coding agents when the Mac has room for them. This page explains the design and the reason for each choice. Values marked *uncalibrated* have not been tested on a 16 GB MacBook Air.

## The model

An agent types `cargo test`. `cargo` resolves to a himem shim. The shim announces its process, waits for the word `run`, and then execs the real `cargo` in the same process. One daemon makes every decision.

```
agent -> shell -> shim (himem named `cargo`)  -- lock, bell -->   daemon (launchd, on demand)
                    waits on a FIFO           <-- ok, say, run --  owns the queue, history, decisions
                    execs in the same pid                          watches the pid with kqueue
```

- **No wrapper stays behind.** The agent sees the real exit code, and signals reach the real process.
- **Nothing runs when idle.** launchd starts the daemon when a caller needs it. The daemon exits 5 minutes after the last job.
- **Decisions use the whole machine.** Free memory already reflects the person's apps and any command that bypassed himem.
- **himem touches only what it starts.** It never pauses, slows, or stops another process. It sets the priority of an agent command once, at launch.

## Why a daemon that launchd starts

The default Codex sandbox refuses sockets and writes under the home directory. It allows a shared lock on a read-only file, a read from a FIFO, and `launchctl kickstart`. himem uses only those three, so a sandboxed command and an ordinary one follow the same path.

The main alternative had no daemon: commands coordinated through kernel locks, with a small helper beside each job. A helper inside the Codex sandbox cannot read a job's exit status or the memory pressure level. A build that failed after two seconds would look like a small build, and himem would then admit too much. The daemon runs outside every sandbox and can read both.

The cost is a dependency on `launchctl` staying available to Codex commands. If it is refused, the command runs at once, unscheduled, and says so.

## Files

Everything is under `~/.himem`. The installer creates it with mode 0700. `~/.himem`, `bin`, and `run` must be folders, not links.

| Path | Purpose |
|---|---|
| `queue` | Empty. A caller holds a shared `fcntl` lock on it, which exposes its pid. |
| `bell` | FIFO. A caller opens it to wake the daemon. |
| `run/<pid>` | FIFO from the daemon to one caller. |
| `daemon.lock` | Held by the daemon. A caller tests it to learn whether a daemon is up. |
| `state.json` | Jobs and machine figures, replaced atomically. Read by `status`, `top`, and a restarted daemon. |
| `history.json` | The last five clean runs of each command, and its highest peak in 30 days. |
| `runs.jsonl` | The last 2,000 commands: expected and measured memory, cores, and time, why each one waited, and whether it was stopped in the queue. For calibration and `himem report`. |
| `path` | The `PATH` of `himem install`, for a shim that is started without a useful one. |
| `path.zsh` | The guard that puts `bin/` first in an agent's `PATH`. |
| `installed.json` | The text of each file that install edited, from before and after the edit. |
| `bin/` | `himem`, and one symlink to it for each managed tool. |

himem forgets a command that did not run for 30 days, and keeps about the 2,000 latest. It sorts them out when it starts, and when there are 2,500. A longer history would take the daemon over 20 MB.

A file that himem replaces is first written as `<name>.himem-<digits>`. `himem uninstall` deletes only these names, and names anything else that it finds and leaves.

## Protocol, version 1

The caller:

1. Opens `queue` read-only and takes `F_RDLCK` at offset `pid<<44 | project`, length 1. `project` is 44 bits of a hash of the Git common directory and the path inside the worktree. The length is the protocol version.
2. Opens `bell` read-only and non-blocking, and keeps it open until step 4 succeeds.
3. If `daemon.lock` is free, runs `launchctl kickstart gui/<uid>/dev.himem`. If that fails, runs the real command unscheduled at once.
4. Opens `run/<pid>`, retrying for up to 3 s. Accepts it only when the greeting is readable immediately.
5. Reads lines until `run`. After an end of file, rings again, at most three times. launchd restarts a daemon that died after about 1 s, so waiting commands survive a crash. After 90 s of silence the daemon hangs, and the caller runs the real command unscheduled.

Every descriptor is close-on-exec, so nothing leaks into the build.

The daemon sends one line at a time: `ok 1`, `say <text>`, or `run`. It writes `ok 1` before it renames the FIFO into place, and repeats `ok 1` when it has sent nothing for 30 s. The caller does not print it. The daemon owns the text of all queue messages, so an old shim prints current text after an upgrade.

The daemon reads the command, folder, and agent of a pid from the kernel. A caller can take a place in the queue and nothing more. The daemon never runs, opens, or writes a path that a caller names.

Six traps that need a standing test:

- `F_GETLK` returns some conflicting lock, not the lowest. Search both sides of every hit.
- `poll` and `kevent` on the FIFO can miss the daemon's death. Use a blocking read.
- `open` on the bell can fail with `EINTR`, even with `O_NONBLOCK`, when a signal arrives while another caller opens the bell. Repeat the `open`. Go's runtime sends such signals to its own process.
- Hold `daemon.lock` as a raw descriptor. The garbage collector closes an unreferenced `os.File`.
- Skip every `PATH` entry that is himem itself, by file identity and by the target `himem` of a link. Otherwise a shim can exec itself, or two copies of himem can exec each other, forever.
- `kevent` can report success while the registration was refused. Check the receipt.

## Job states

```
 lock + bell            Decide: start        NOTE_EXEC          NOTE_EXIT
------------> Waiting -----------------> Granted -------> Running -------> gone, history updated
                 | NOTE_EXIT                | NOTE_EXIT
                 v                          v
        place kept 10 minutes              gone
```

- A job is identified by pid and process start time, so a reused pid never matches.
- A job waits only while its process holds the lock on `queue`. The lock ends at exec and at the end of the process. The kernel event tells which. A job that did the exec without a `run` is running unscheduled. The daemon then counts its memory and processor use and reserves nothing for it.
- The daemon publishes a start before it sends `run`, so a crash in between does not lose the reservation. If the disk is full, commands still start, and a crash then loses it.
- A command whose ancestor is an admitted job runs at once. A job never waits for itself.
- A job lasts while any of its processes still makes progress, even after the command itself exits. A script that leaves a build running in the background keeps its reservation. If what it leaves behind does no work for about 4 s, as with a compiler server, the job ends. Once it has done some work, it gets 15 s without any. himem misses a program that was started less than 2 s before the command ended, unless it is a managed one.
- A restarted daemon reloads `state.json` and keeps the jobs that still match, and the turns of each session. Waiting callers ring again and keep their arrival time and start tag. A job whose own process has ended is not restored, and what it left behind counts only through free memory.

## Admission

`Decide` is a pure function over a snapshot. It runs on each arrival, exit, and sample. A job cannot be paused or killed, and memory cannot be taken back, so a start is final. Each rule below has one purpose: to know enough before the start.

```
free  = free + speculative + purgeable pages, + half of the other file cache while pressure is normal
floor = max(1 GiB, RAM / 16)
room  = free - floor - sum of claims
fits  = memory is not short, the Mac is not hot, estimate <= room, and processor demand + its cores <= limit
```

1. **Fits.** Start the head of the queue while it fits.
2. **Alone.** If no running job blocks it, start the head, whatever its size and the pressure. Waiting would not help.
3. **Small.** A job known to need at most RAM/64 and one core starts at once, while such jobs together stay under RAM/64 and two cores. An idle small job still counts, because it can wake up. The head may use the memory that small jobs hold, so they never block it.
4. **Early.** A later job may pass a blocked head when it fits with its full 30-day peak and does not hold the head back.

### Who is next

One session can send ten builds at once through its subagents. In arrival order, everyone else would wait for all ten. himem therefore takes turns between sessions and keeps arrival order inside a session. The method is start-time fair queueing ([Goyal 1996](https://ccr.sigcomm.org/archive/1996/conf/goyal.pdf), and [Jin 2004](https://www.cs.unc.edu/~jasleen/papers/sigmetrics04.pdf) for several jobs at once), with the larger share of memory or cores as the cost, as in [DRFQ](https://people.csail.mit.edu/matei/papers/2012/sigcomm_drfq.pdf).

```
cost  = max(memory / (RAM - floor), cores / limit) * run time
start tag of a job = max(clock when it arrived, finish tag of its session)
```

- The waiting job with the lowest start tag is the head. Ties go to the earlier arrival.
- A job gets its tag at the moment when it becomes the first waiting job of its session. The tag never changes after that. A tag that moved with later use would let a session's own quick tests push its large build back for ever.
- When a job starts, its expected cost moves the finish tag of its session and becomes the job's reserve. The job then uses up the reserve as it runs, and adds to the finish tag when the reserve is gone. What is left goes back when the job ends or stops making progress. Time without progress is free, so a dev server does not hold its session back.
- When a head starts, the clock moves to its tag. An idle session therefore saves up no credit, and past use needs no decay setting. All tags return to zero when nothing waits and nothing makes progress. himem forgets a session that had no command for 10 minutes.
- A job that has waited for an hour goes first, whatever its tag. Otherwise an endless row of new sessions could pass it for ever, because each one starts at the clock.

A session is the outermost agent process, so all subagents of one session share one turn.

The price is that a burst finishes later than it would in arrival order, because others get their turns.

### Passing the head

A job that passes cannot be stopped if it takes too long. himem knows two safe cases:

- **It ends in time.** The longest of its last five runs, times 1.25, ends before the head's predicted start. It needs at least two runs on record.
- **It is short.** Its longest run is under 10 s. Each such pass uses up its run time from a budget of max(30 s, a quarter of the head's usual run). When the budget is gone, only the first case remains.

An unknown command never passes. himem does not limit passing by the time that the head has waited. Such a limit turns passing off exactly when the queue is long, and the head gains nothing from it.

### What a running job holds

A **claim** is memory that a job has yet to use: `max(0, estimate - footprint)`. After 2 s, three of five full builds measured here had reached 7 to 31 % of their peak, so free memory alone admits too much.

**An estimate that proves too low goes up.** When a job passes its estimate, the new estimate is the larger of its 30-day peak and 1.2 x its highest footprint. This repeats. A job that outgrows its estimate is the one that needs a claim most.

**A claim ends when the peak is behind the job.** Otherwise a wrong estimate blocks the queue on an idle machine. A job **settles** when its peak has not grown by 5 % for a while: 60 s if it demands less than one core, and 5 minutes if it is busy, because a build can compile for minutes before a large link step. A job with a usual run time must also have run for twice that time. After it settles, its claim falls evenly to zero over 60 s.

**Processor demand** is the estimate for the first 15 s of a job. After that it is what the job's processes used or waited for, averaged over the last 15 s. `docker build`, `gradle`, and `bazel` hand their work to a process that himem did not start. They keep their estimated demand until they exit, and count as progressing. A `make` that runs `docker build` does the same for that time. Short-lived children count through the processor time that their parent collects from them.

A job is **progressing** when, over the last 15 s, its demand is at least 10 % of a core, or it moves at least 1 MB/s to or from the disk. A job that is not progressing has no claim. A progressing job blocks rule 2, with two exceptions:

- It has settled with no claim left and demands less than one core. A light file watcher never ends, so waiting for it does not help.
- It has settled and the head has waited 10 minutes.

These rules cover seven cases:

- A dev server that has booted is idle. It counts for the memory it uses and blocks nobody.
- Two jobs that wait for each other stop blocking the queue after 15 s.
- A hung job stops holding memory it never took.
- A job slowed by the person's apps still counts, because waiting for a processor is progress. himem does not add more work on top.
- A first build that runs for an hour still blocks rule 2, so nothing starts on top of it when memory is short.
- A light command that himem has never seen gives its claim back after two minutes.
- A command that grows past its history gets a new claim.

### What a command is expected to need

| Value | Rule | 16 GB, 10 cores | |
|---|---|---|---|
| Unknown command | min(4 GiB, 3/16 of RAM), 3/4 of the cores | 3 GiB, 7.5 | *uncalibrated* |
| Known command | the larger of two peaks: the highest of the last five clean runs, and three quarters of the highest in 30 days | | *uncalibrated* |
| New arguments of a known family | its 30-day peak, up to the estimate for an unknown command. Above that, the highest of its last five clean runs. If all five are below that estimate, the command counts as unknown. | | *uncalibrated* |
| Time left of a running job | the mean of those of its last five run times that are longer than it has run. If none is, the time is not known. | | |
| Core limit | 1.5 x cores | 15 | *uncalibrated* |
| Memory is short | macOS reports critical pressure, or a warning while swap grew 256 MB in 20 s. Clears below 128 MB in 20 s. | | *uncalibrated* |
| Hot | macOS reports thermal level trapping or sleeping | | *never observed* |
| Samples | 0.05, 0.1, 0.25, 0.5, and 1 s after a start, then every 2 s. Every 30 s when all jobs have been idle for 2 minutes and none waits. | | |

- **No margin on top.** An estimate is already the highest recent peak, commands rarely peak together, and the floor covers the rest. In the simulation, a margin of 1 + 1/(2n) after n runs cost 8.0 % (± 0.8) of the finished commands and saved no time over memory.
- **Same words, different cost.** Five builds with nothing to do must not make a build look free, because every worktree rebuilds after a rebase. Three quarters of the 30-day peak limits that error to a third. In the simulation, half of the peak raised the time over memory after a rebase from 3 to 35 s per hour, and the full peak cost 5.9 % (± 0.7) of the finished commands. Rules 3 and 4 use the full 30-day peak, because rule 3 does not check whether the job fits, and rule 4 is optional.
- **Fresh worktrees.** himem learns the first run of a command in a folder, also a failed one, apart from its later runs. One command's peak differed about 9 times between a fresh build and a repeat. All worktrees of a repository share both records. Until a command has run again in a folder, the record of its first runs counts, because a first build does more work than the next ones. After that, the peak of the first runs still counts toward the 30-day peak. Otherwise, one repeat with nothing to do would hide that the next run can build everything.
- **New arguments.** `pytest a::test_b` has no history of its own. It uses its family, once the family has three clean runs. The family is the tool, its subcommand or script name, and the project. For `go run`, it also includes the program, because two programs have nothing in common. The estimate is the family's 30-day peak while that peak is at most the estimate for an unknown command. Above that, only the highest of the family's last five clean runs counts. If those five are all small, the family once needed much and lately did not, so himem treats the new command as an unknown one, also for its cores. When the new command passes its estimate, all of the family's 30-day peak counts. Without this rule, one large test in 30 days made every new test wait for memory that it never used. In a simulation where 2 % of the tests need 7 GB, the rule finished 10 % more commands than the full peak did, and himem was over memory for 98 instead of 91 s per hour. With 10 % large tests, it finished 8 % more, for 169 instead of 117 s per hour.
- **Commands that wait.** himem estimates them again whenever a command ends, because that run can be the first to show what they need.
- **Runs that himem did not see to the end.** When the last sample is more than 4 s old at the exit, the run can raise an estimate and never lowers it.
- **Servers.** `next start` runs until someone stops it, so SIGHUP, SIGINT, and SIGTERM are its normal end. A run that one of them ended counts as clean if the server had settled. A crash or a SIGKILL does not count. Without this rule, himem would never learn what the server needs, and would treat it as an unknown command every time.
- **What a server does not teach.** Its run time says when someone stopped it, so himem predicts no end for it and never lets it pass the head under rule 4. The person's apps come and go while it runs, so himem learns nothing about work done elsewhere. The server on the next port can be another app, so himem learns nothing about the family.
- **Servers that grow late.** A server can settle at a small size and need much more later. himem then lets the next command start beside it, and the first time, the two can need more memory than the Mac has.
- **Servers that himem does not learn from.** `npm start` and `npm run dev` can run any script. A script that waits for a lock until a time limit stops it looks like a small server. `next dev` compiles when someone opens a page, which can happen long after it has settled. A stopped run of these counts as a failed run.
- **Failed runs.** Any other failed or stopped run can raise an estimate and never lowers it. A build that waits for a lock until a time limit stops it looks small too. If a command has no clean run in any folder, a failed run counts only when it lasted 30 s or more.
- **Work done elsewhere.** himem compares the fall in free memory during a run with what the running jobs explain. The rest counts toward the peak, up to the estimate for an unknown command. The smallest rest of the last three runs is used, so an app that the person opens once does not count for long. This comparison counts half of the file cache at every pressure level. Otherwise, a change of the level would look like a fall in free memory.
- **Short peaks.** A link step can come and go between two samples. macOS keeps the highest footprint of each process, and himem uses it as a lower bound.
- **Very short runs.** A run that ended before any sample counts as RAM/64.

On a 16 GB Mac with apps open, a command that himem has never seen usually runs alone. That is a choice. An unknown build can need far more than 3 GiB, and himem cannot take memory back.

`runs.jsonl` keeps the last 2,000 commands with what himem expected and what they took. The uncalibrated values can be tested against it.

### Pressure and heat

**A pressure warning is not a stop.** macOS warns when compressed memory takes more room than all other memory that it can use. Free memory does not clear the warning, so it can outlast the build that caused it. During a warning, only pages that need no work from macOS count as free. himem ignores swap growth while pressure is normal, because macOS also swaps to tidy its compressed memory.

**Memory demand is the one load that priority cannot contain.** When an agent command needs memory that is not free, macOS compresses other pages on threads that outrank every app. Admission is the only protection against that.

**Heat does not lower the core limit.** In a [published test](https://github.com/uliano/maccorespeed), a fanless M5 Air reached the level `heavy` after 113 s of full load and stayed there. It kept all cores busy at a lower clock and lost 19 % of its output for 55 % less power. A limit at the core count does not cool a Mac whose cores are full. It only makes short jobs wait. A lower limit might speed up the person's apps. That needs a test on a fanless Mac. `himem status` names heat as a reason for slow work.

### Priority

Agent commands run through `taskpolicy -c utility`. macOS puts the person's apps ahead of utility work, however many threads that work has. In a short test with 18 busy threads on 18 cores, a foreground probe's 99th percentile wake-up delay fell from 5.05 ms to 0.50 ms, and the background work lost 4.3 % of its throughput. The person's own heavy work can slow an agent command by over 90 %. `himem status` reports that as slow, not stuck.

The clamp reaches only what the command starts. Docker's virtual machine and a build service that was already running keep their own priority. Agent work also shares the clock speed of the cores with the person's apps.

## What agents see

A command that starts within 1 s prints nothing, unless memory is short. Otherwise himem writes to stderr.

```
himem: NOT STARTED YET: `cargo test` is queued, position 2 of 3 for now. Other agent commands hold the memory it needs, or will need it.
himem: Expected start: in about 1m40s. It starts by itself, so keep it running and do not start a second copy. Details: himem status
himem: If it is stopped before a line that says "starting", it did nothing and is safe to run again.
```

The reason is one of these:

- `Other agent commands hold the memory it needs, or will need it.`
- `Other apps on this Mac are using the memory it needs.`
- `It is expected to need more memory than this Mac can give, so it waits to run alone.`
- `The running commands are expected to need the processor cores.`
- `The Mac is too hot to start another command beside the running ones.`
- `macOS reports that memory is short.`
- `Another command is ahead of it in the queue.`
- `Another agent has had less of this Mac, so its command goes first.`

Later lines:

| When | Text |
|---|---|
| After 30 s, 1 min, 2 min, then every 2 min | ``himem: still queued after 1m30s: `cargo test`, position 1 of 3 for now. Expected start: in about 40s.`` |
| Started after a wait | ``himem: starting `cargo test` now, after 2m5s in the queue. The output below is its own.`` |
| Started by rule 2 while memory is short | ``himem: starting `cargo test` now. Memory is short, but no other agent command is running, so waiting would not help. It may be slow.`` |
| Started while other work fills the processor | ``himem: starting `cargo test` now. Other work is using most of the processor, so it may be slow. `himem status` shows whether it is making progress.`` |
| Stopped by a signal while queued | ``himem: stopped while still queued. `cargo test` never started, so this is not a failure of the command.`` |
| Started by rule 2 past a settled job | ``himem: starting `cargo test` now. Memory is short, and waiting for the commands ahead would not help. It may be slow.`` |
| himem cannot schedule | ``himem: starting `cargo test` now without scheduling, because himem is not answering. The command itself is not affected.`` |

Rules for every message:

- A position can get worse, because sessions take turns. The text says `for now`, and an expected start is an estimate.
- himem gives a time only when each running job it depends on has a history. Otherwise it says that the time is not known. It never names a cause that `Decide` did not find.
- No message holds a phrase that Codex reads as a sandbox denial. A test checks this.
- After any queue message, a line with the word "starting" comes before the command runs. If stderr is full, the command waits up to 1 s for a reader to take that line, and then runs without it.
- Each write to stderr gets up to 0.5 s to end. A write to a busy disk can take 40 ms, and an exit drops a write that has not ended. If stderr is full when a signal stops a queued command, the shim exits at once without its last line.
- himem shows the tool and the plain words before the first flag or URL, and nothing after. Other agents can read this text, and flags and URLs can hold secrets.
- A closed or full stderr never stops a command. The shim ignores `SIGPIPE` while it waits and restores it before exec. Agents often add `2>&1 | head -n 20`.
- himem never exits by itself while a command waits, and never invents an exit code. A shim stopped by signal *n* exits with 128 + *n*. `SIGALRM` stops it too, because `perl -e 'alarm 60; exec @ARGV'` is how macOS users set a time limit. A signal that the parent ignores, as `nohup` does, does not.

**himem prints nothing about the queue when stdout and stderr are the same pipe.** Agents write `build 2>&1 | head -n 5` and `tool --json 2>&1 | jq`. A himem line there would replace the output that the agent asked for, or break the parser. Claude Code captures output in one regular file, and Codex in two pipes, so a command without a pipe still gets every message in both. When the real tool is missing or cannot start, there is no other output, so himem says that in a pipe too.

`himem status --json` is for programs. Times are RFC 3339, durations are seconds, and `null` means not known.

| Field | Meaning |
|---|---|
| `current` | `false` when himem last looked over 90 s ago. The lists then hold what it saw, and commands can have ended since. |
| `reason` | Why a command waits: `memory`, `apps`, `size`, `cores`, `hot`, `short`, `behind`, or `turn`. In the order of the list above. |
| `progress` | `working`, `slow` (other work holds the processor), `idle`, or `elsewhere` (the work runs in a process that himem did not start). |
| `exit` | The exit code, or 128 plus the signal. `null` when the command never ran, and also when himem missed its end. `started_at` tells which. |

Two other channels cover the silent case. `himem status` works in every sandbox, and lists recent commands with the time each one waited. A short text at session start tells the agent that himem is in the path, that a piped command can wait without a message, and that `himem status` explains it.

A running command cannot receive a new message, because no himem code remains in it. An agent learns that a job is slow from `himem status`.

### What a person can watch

A person opens `himem top` with one of three questions. Is my agent stuck, and when does its command start? Why is my Mac slow, and who has the memory? What can I do about it? The screen shows what answers them, and nothing else.

```
 ● The Mac is fine                                              ? help   q quit

  Memory  ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓█████████████▒▒▒▒▒▒▒▒▒▒▒············
          ▓ apps  7.7   █ agents  3.0   ▒ reserved  2.6   · free  2.7 GB

 Running                                                      uses
   2m05s  cargo build          working, ~1m left            2.1 GB  …/himem

 Waiting                                                     needs
   1m12s  xcodebuild test      starts in ~2m                3.4 GB  …/walks/ios
     20s  cargo test           in line                      3.0 GB  …/himem
```

- **Memory.** The four parts add up to the memory of the Mac. Reserved memory is what himem expects the running commands to still need, and what it keeps free for macOS. Without that part, a command would seem to wait beside free memory. The free part is the room for the next command.
- **Running.** Each command says in words how it goes. The time left is the usual time of that command, less the time that it has run.
- **Waiting.** The commands are in the order of the queue. Each one says when it starts. If himem cannot predict that, it says what the command waits for.

`?` explains the words and the shapes. A window that is too small for every command says how many it leaves out.

These things are not on the screen, because no answer needs them: the use of the processor, the past, commands that ended, and the inner figures of the scheduler. A command that lacks processor time says `slowed by other work`. An agent already has the result of its own command. `himem status` has more figures, and the commands that ended.

| Colour | Meaning | Also shown by |
|---|---|---|
| cyan | memory for agents | `█` and `▒` |
| green | it goes as it should | `●` and `working` |
| yellow | it is slower than it could be, and nothing is wrong | `slowed`, `longer than usual`, and what a command waits for |
| red | the Mac is in trouble | `▲` |

A command that is only in line has no colour. The colours come from the theme of the terminal, and `NO_COLOR` turns them off.

### What a person can send

`himem report` prints one text for the authors of himem: a summary, the result of `himem doctor`, the state, and `runs.jsonl`. The daemon collects all of it anyway, so a person who noticed nothing at the time can still send evidence days later.

- himem never sends anything. It has no network code.
- The report leaves out the folder of each command, and writes `~` for the home folder. It holds the first words of each command, as `himem status` does, and those can name a project or a script.
- It goes to stdout. himem would need a permission of macOS to write to the desktop, and an agent in a sandbox can choose a folder that it may write to.
- A command that ran while the daemon did not answer leaves no entry, because only the daemon writes the log and a sandbox would not let the caller do it. The report says so.
- After an update, the old daemon goes on until it has been idle for 5 minutes. Each entry names the version of its daemon.
- A himem that is broken or missing still gives a report, because that is when one is asked for.
- Each entry holds what may have slowed the run: the free memory at its start, the lowest free memory until its end, what macOS wrote to swap in that time, and whether other work held the processor.
- The summary counts commands that used less than half of the memory that himem expected, and at least 1 GB less, because memory held for nothing makes others wait. It counts apart those whose estimate may be right, because free memory fell for another reason, such as work in Docker.
- The summary counts programs that SIGHUP, SIGINT, or SIGTERM ended apart from errors, because a stopped server is not a failure.
- Two entries show an agent that misread the queue: a command that was stopped while it waited, and a second copy in the same session of a command that was still waiting.

### What happens to a report

A report can hold a password that someone typed as a plain word. No pattern finds such a word, so `tools/reports` does not look for secrets. It rebuilds the report from what is known to be harmless.

- `go run ./tools/reports add FILE` reads the report into the types that himem writes, and saves a copy in `~/himem-reports`.
- The copy keeps the numbers. It keeps a word of a command only if a list of tools, subcommands, and common script names holds that word. Every other word becomes a label such as `word3`, and the same word gets the same label in the whole report.
- Only a space or a colon ends a word. If a hyphen did too, `dev` could stay from a password such as `my-dev-pass`.
- A text field without a rule is saved empty. A field that someone adds to `state.Run` therefore shows nothing until it has a rule.
- Times keep what the tester's clock showed when the report was made. The time zone goes, because it tells where the tester lives. A time from before a change to or from summer time is therefore an hour off that clock, but each wait and run keeps its length.
- `add` prints none of the words that it replaced. It does not change the file that the tester sent, and that file still holds everything.

`go run ./tools/reports show NAME` prints the summary, the failed checks, and the five longest waits. For each wait it prints what the waiting command was expected to use, and the highest that it used if it ran, because an estimate that is too high can cause the wait itself. It also names the commands that ran meanwhile, also those that had not ended when the report was made. With a time, such as `"29 Dec 15:00"`, it prints each command that waited or ran within 15 minutes of that time. An older himem logged less, and `show` prints `-` for what it did not log.

The copy stays out of git too, because its times and sizes still describe one person's day. `.githooks/guard` refuses a file that holds text of a report or of `show`. It also refuses every kind of file that is not on its list. A log was once pushed as a `.tsv`, and no search for the text of a report would have found it. The made-up report among the tests of `internal/top` is allowed by its content, not by its name. When you change it, add its `git hash-object` to the guard.

| Where | What it checks |
|---|---|
| `.gitignore` | keeps `himem-report*`, `runs.jsonl`, `*.tsv`, and `*.csv` out of `git add -A` |
| Before a commit | every file that the commit would hold |
| Before a push | the whole history of what is pushed, so also a file that a later commit deletes |
| CI, on each push to any branch | the whole history of the branch |

`add` copies the hooks into the `hooks` folder of the clone, which all worktrees share. The setting `core.hooksPath` would name a folder of the branch instead, and an older branch without that folder would have no guard. If you have a hook of your own there, `add` leaves it alone and stops until you move it. It writes over the hooks that it put there itself, also when you have edited them.

The guard has these limits:

- `--no-verify` skips the hooks. CI then fails, but the file is on GitHub by that time.
- The guard does not read commit messages or the text of a pull request.
- It does not recognise a row that someone copied into Go code, or a report in UTF-16.

## Getting into the path

himem uses `PATH` shims and never rewrites a command. Rewriting let a denied command run in Claude Code, and broke allow rules in Codex.

| Agent | Path | Session text |
|---|---|---|
| Claude Code | A `SessionStart` hook appends an `export PATH` line to `$CLAUDE_ENV_FILE` | The same hook, and `SubagentStart` |
| Codex, OpenCode | One guarded line in `.zshenv` and `.zlogin` | A marked block in `~/.codex/AGENTS.md` |

The two zsh files are in `$ZDOTDIR`, or in the home folder when it is not set. With `$ZDOTDIR` set, an existing `~/.zshenv` gets the line too, because an agent started from the Dock reads that one.

The guarded line acts only when an agent's variable is set and the shell is not interactive, so the person's terminal is unchanged. There, `himem` is `~/.himem/bin/himem`, and `install`, `uninstall`, `doctor`, and the result of `doctor` in `report` name commands with the path that they were started by. Hooks end in `|| exit 0`, so a himem that is gone or broken shows no error in every session.

himem manages only the subcommands that do heavy work, such as `cargo build` and `cargo test`. `cargo --version`, `cargo metadata`, and every subcommand that is not in the table run the real tool at once. So do questions to a managed subcommand, such as `cargo build --help`, `make -n`, and `xcodebuild -list`.

Two managed commands in one pipe can block each other when the second must wait. himem sees that neither makes progress and starts the second after about 15 s.

A few things about a command change, because the shim is a Go program and starts the tool through `taskpolicy`:

- A scheduled tool gets its full path as `argv[0]`.
- A signal that the parent ignores stays ignored only if it is `SIGHUP` or `SIGINT`. The Go runtime resets the others.
- A standard stream that the parent closed is open on `/dev/null`.
- When a variable is in the environment twice, the tool gets only the first one.
- `GODEBUG` settings that print, such as `inittrace=1`, also print for the shim.

These bypass himem: absolute paths, `xcrun xcodebuild`, `env -i`, `node_modules/.bin/x` by path, `zsh -lc` inside Claude Code for tools in `/etc/paths`, and `/bin/bash` in Codex. Their memory still counts.

### Editing a person's files

Install edits files that belong to a person: the settings of Claude Code, `AGENTS.md`, the zsh files, and a launchd plist. `installed.json` holds the whole text of each from before and after the edit, with mode 0600, because dotfiles can hold secrets.

- **Taking himem out.** If a file still holds the text from after the edit, it gets the earlier text back, byte for byte. A file that himem made is deleted. If the person has changed the file since, only the recorded lines or hook groups go. If they are not there exactly once, or zsh would read them as part of the command above, the file stays as it is. himem names each file that still holds an entry, and says what to delete. It looks in the recorded files, where the variables point now, and in the usual places.
- **Install, repair and upgrade are one path.** For a file without today's entry, install takes the old entry out, saves the record, and writes the new entry. A file never holds an entry that the record does not know.
- **There is no rollback.** Undoing an install would mean deleting from files that a person may have saved in the meantime. A failed install stops, and says what is in place. `himem install` continues from there, and `himem uninstall` takes it out. The files of the agents come last, so a session never hears of a himem that does not work.
- **A running daemon stops before its files are replaced.** When the queue, the bell or the lock is missing, install stops the job first, because a daemon that holds the old file would never hear from new callers. An install that stops in between then leaves a job that the next one starts.
- **Without a sound record, himem changes no file of the person's.** A version, a checksum, and the launchd job that every install has show whether it is sound. Uninstall then names the files that hold an entry, stops the job, and removes `~/.himem`.
- **A save during setup.** To replace a file, himem exchanges it with the new file in one step. To delete a file, himem moves it to an unused name beside it. In both cases himem checks the file it actually moved before deleting it. If an editor saved a change after the last check, himem puts the save back and stops. If another save arrives or himem cannot tell which file holds the last edit, it names both files. When creating a file, himem stops if another file has appeared.
- **A stopped run can leave a file beside the original.** A file named `<name>.himem-<digits>` can hold himem's new text, the previous file, or the only copy of a recent save. Check it before deleting it. Install and uninstall name these files outside `~/.himem` and leave them alone.
- **Some files cannot be changed yet:** they or their folder are read-only, locked, or closed by an access list, they have several hard links, or a link to them leads to a disk that is away. himem names the cause and the command that lifts it. Install goes on without the file. Uninstall takes himem out of the other files and stops there, because it needs the record until the last entry is out.
- **Some files are left alone:** settings that are not plain JSON with unique keys, files of another user, and entries that the person has edited. A launchd job with himem's label that himem did not make stops the install.

These rules cover a person or a tool that changes files between two runs, or saves one during a run. They do not cover an attacker who swaps folders during a run.

On a Mac, `go run ./tools/checksaves` tries an atomic editor save at each file operation it watches on a temporary Claude settings file. It checks the saved value after install, upgrade and uninstall, including when setup stops.

### The install script

`curl … | bash` runs `install.sh`, which installs himem, updates it, and checks the setup. What it does first depends on the himem that it finds:

| State | When | First step |
|---|---|---|
| Fresh | `~/.himem/bin/himem` does not exist or cannot run | Download the latest release |
| Current | `himem version` prints the tag of the latest release | None |
| Old | `himem version` prints anything else, or fails. A build from source is in this state. | Download the latest release |

In every state, the script then runs `himem install` and `himem doctor`. Install repairs what is wrong and adds shims for tools that are new on this Mac. The script says Ready only when doctor finds no fault and at least one agent finds the shims.

- **The checksum has to match before the download runs.** The script compares the archive with `checksums.txt` of the same release. The comparison finds a damaged download. It does not prove who made the release. The attestation does, and [How a release is made](#how-a-release-is-made) explains it. The script does not check the attestation, because that needs `gh` and an account.
- **A script that arrives in part changes nothing.** Everything before the last line only sets variables and defines functions.
- **The script stops at a link.** himem finds its home folder by the real path of its own file. If `~/.himem` led to another folder, install and doctor would work on that folder, and the agents of this home would miss the shims.
- **Only the script has colours.** Agents and logs read the output of `himem install` and `himem doctor`, so that output stays plain. The script reads it too, from stdout only, because macOS can print notices of its own on stderr.
- **himem has no network code.** `curl` does the download, so the himem that runs beside every build never connects to anything.

### How a release is made

A person starts the `release` workflow on GitHub with a version, and the owner of the repository approves the result. [Release himem](release.md) lists the steps, and the settings of the repository that the rules below need.

| Job | What it does | What it can reach |
|---|---|---|
| `test` | Runs the `ci` workflow on the commit | Reads the code |
| `build-macos`, `build-linux` | Build himem, each on its own system | Read the code |
| `package` | Stops unless both builds have the same checksum, then makes the archive and `checksums.txt` | Nothing |
| `tag` | Waits for approval, then pushes the tag | The key that can push a tag |
| `publish` | Signs the checksums, then creates the release | Creates releases and attestations |

- **Code from this repository never runs beside a credential that can write.** The jobs that run it can only read. `tag` and `publish` run only `git`, `gh`, and actions of GitHub.
- **Each job checks what it gets.** Every job of a run can replace the files that one job leaves for the next, and `test` executes code that is not in himem. So a job also passes on the checksum as an output, which only that job can set, and the next job compares.
- **Two systems have to agree on the binary.** A changed runner image would have to change both in the same way. Both use the Go release that `go.mod` names, so the comparison does not find a fault in Go itself.
- **Write access to the repository is not enough to create a tag, and every release needs one.** Only a deploy key can create a tag. The repository has one, only the `release` environment holds it, and the environment takes only `main` and waits for approval. A change reaches `main` only through a pull request.
- **The files and the tag of a release do not change.** Immutable releases lock both. The title, the notes, and the mark for the latest release stay open to change.
- **`publish` checks the public release.** It compares the files with its own, because a release is a draft for some seconds and a draft is not locked. It also checks that immutable releases are on. It finds a fault only after the release is public.
- **The attestation covers the binary too.** Install copies the binary without a change, so a person can check the himem that runs on their Mac.
- **A run on another branch than `main` releases nothing.** It runs every job before `tag`, so a change to the workflow can be tried first.

Someone with write access, or with a stolen account that has it, can still do harm in these ways:

- They can delete a release, or mark an older one as the latest. The install script then installs that older himem.
- They can attach a release of their own to a new tag in the minute before `publish` does. They can also change the draft. `publish` then fails, but the install script has no way to know, and installs their file until the owner deletes the release. The attestation does not match that file.

The owner of the repository can turn all of this off, so nothing here protects against a stolen owner's account.

## Modules

```
main.go             picks shim, daemon, or subcommand from argv
internal/sched      Decide, estimates, and their types. Pure. Standard library only.
internal/words      what himem says in more than one place, and names made harmless
internal/state      the shape of state.json, shared by the daemon and its readers
internal/mac        everything read from macOS
internal/caller     announce, listen, exec, and the table of managed commands
internal/daemon     event loop, state, history, and message text
internal/setup      install, uninstall, doctor, hooks
internal/top        dashboard, status, and report, drawn from the files of the daemon
tools/reports       takes in the reports of testers. Not part of the himem binary.
tools/lab           a himem in a home folder of its own, to try a change. Not part of the himem binary.
tools/check         what a commit has to pass, here and in CI. Not part of the himem binary.
tools/checksaves    checks for lost saves during install, upgrade and uninstall. Not part of the himem binary.
```

himem has one dependency, `golang.org/x/sys`, and builds without cgo.

## What the simulation says

`internal/sched/model_test.go` models a 16 GB, 10-core Mac under 12 mixes of commands, for 2 hours with 48 random seeds. It is a model. The costs of commands, of swapping, and of heat are assumptions, so it can compare policies and cannot predict a real Mac. `internal/sched/AGENTS.md` says how to run it.

| Per hour | No control | Two at a time | himem |
|---|---|---|---|
| Apps use 8 GB: commands finished | 56 | 275 | 214 |
| Apps use 8 GB: seconds over memory | 3345 | 75 | 1 |
| Apps use 11 GB: commands finished | 23 | 189 | 153 |
| Apps use 11 GB: seconds over memory | 3583 | 1820 | 439 |
| Burst of subagents, half of it heavy: commands finished | 31 | 165 | 175 |
| Burst of subagents, half of it heavy: seconds over memory | 3194 | 3 | 2 |

- **A fixed limit of two finishes more commands in 8 of the 12 mixes.** It gambles that two large commands seldom meet, and often wins. himem reserves the peak of each command, because it cannot take memory back. The gamble loses when the person's apps are large: the Mac is then over its memory for half of the time.
- **Waits have a longer tail than with two at a time**, for example 302 s against 136 s at the 95th percentile with 8 GB of apps. A large command waits for room, and small ones pass it.
- **With 11 GB of apps, himem is over memory for about 12 % of the time**, and for more than 90 % of that time a single command is running. That command alone is too much, and rule 2 starts it because waiting would not help.
- **When everything rebuilds after a rebase, himem is over memory for 0.1 % of the time.** It was 1.3 % before the peak of a first build counted for its repeats.
- **Turns between sessions** cut the 95th percentile wait of a lone session beside a burst from between 273 and 496 s to between 116 and 144 s. The bursting session pays: its own rises from between 408 and 716 s to between 543 and 1108 s. These come from 8 seeds.

## Targets

These were set before himem was measured. The README reports each result, also a missed one. himem is judged against them and not against other tools, which it does not run. One target changed after the first simulation: the wait of other sessions during a burst was a median, at most a quarter. That median is zero in either order, so it says nothing.

| Target | Limit |
|---|---|
| A managed command that need not wait | starts at most 10 ms later, median |
| A command of a managed tool that himem lets through, such as `cargo --version` | at most 6 ms, median |
| The daemon with 10 running commands | at most 0.3 % of one core, and 20 MB |
| The daemon with nothing to do | no process after 5 min |
| A command that waits longer than 1 s | says so, says why, and says when it starts |
| What a command writes, its exit status, and its signals | the same as without himem, apart from the list under "Getting into the path" |
| The daemon is killed at any moment | no waiting command is lost, and none starts twice |
| A waiting command that fits | is never held back without a reason that `himem status` names |
| One session starts many commands | the 95th percentile wait of the other sessions is at most 60 % of that in order of arrival (simulated) |
| Commands with a history | together stay within memory at least 99 % of the time (simulated, and counted with first runs included, which is stricter) |
| `himem uninstall` | gives every file that nobody changed since back byte for byte |
| Outside code | one Go module, and no third-party action in CI |

## Not in version 1

- **Stopping or pausing a job for memory.** Pausing frees no memory and breaks test timeouts. Other tools stopped valid runs.
- **Slowing a running job.** `taskpolicy -b -p` can move one to the slower cores, which might help a person who returns to a busy Mac. It also makes the job hold its memory 3 to 4 times as long. It needs a test on a fanless Mac.
- **Changing `-j` or other flags.** That changes the agent's command.
- **Settings and priorities.** No evidence yet that anyone needs them. `HIMEM=off` skips the queue.
- **Gemini CLI, bash shells, Intel Macs, and Linux.** No tested way in.
