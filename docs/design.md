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

Everything is under `~/.himem`. The installer creates it with mode 0700.

| Path | Purpose |
|---|---|
| `queue` | Empty. A caller holds a shared `fcntl` lock on it, which exposes its pid. |
| `bell` | FIFO. A caller opens it to wake the daemon. |
| `run/<pid>` | FIFO from the daemon to one caller. |
| `daemon.lock` | Held by the daemon. A caller tests it to learn whether a daemon is up. |
| `state.json` | Jobs and machine figures, replaced atomically. Read by `status`, `top`, and a restarted daemon. |
| `history.json` | The last five runs of each command. |
| `bin/` | `himem`, and one symlink to it for each managed tool. |

## Protocol, version 1

The caller:

1. Opens `queue` read-only and takes `F_RDLCK` at offset `pid<<44 | project`, length 1. `project` is 44 bits of a hash of the Git common directory and the path inside the worktree. The length is the protocol version.
2. Opens `bell` read-only and non-blocking, and keeps it open until step 4 succeeds.
3. If `daemon.lock` is free, runs `launchctl kickstart gui/<uid>/dev.himem`. If that fails, runs the real command unscheduled at once.
4. Opens `run/<pid>`, retrying for up to 3 s. Accepts it only when the greeting is readable immediately.
5. Reads lines until `run`. After 90 s of silence or an end of file, rings again, at most three times.

Every descriptor is close-on-exec, so nothing leaks into the build.

The daemon sends one line at a time: `ok 1`, `say <text>`, or `run`. It writes `ok 1` before it renames the FIFO into place, and sends a line at least every 30 s. The daemon owns the text of all queue messages, so an old shim prints current text after an upgrade.

The daemon reads the command, folder, and agent of a pid from the kernel. A caller can take a place in the queue and nothing more. The daemon never runs, opens, or writes a path that a caller names.

Five traps that need a standing test:

- `F_GETLK` returns some conflicting lock, not the lowest. Search both sides of every hit.
- `poll` and `kevent` on the FIFO can miss the daemon's death. Use a blocking read.
- Hold `daemon.lock` as a raw descriptor. The garbage collector closes an unreferenced `os.File`.
- Skip every `PATH` entry that is himem itself, by file identity. Otherwise a shim can exec itself forever.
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
- A command whose ancestor is an admitted job runs at once. A job never waits for itself.
- A restarted daemon reloads `state.json` and keeps the jobs that still match. Waiting callers ring again and keep their arrival time.

## Admission

`Decide` is a pure function over a snapshot. It runs on each arrival, exit, and sample.

```
free  = pageSize * (free - speculative + (external - speculative) / 2)
floor = max(1 GiB, RAM / 16)
room  = free - floor - sum over progressing jobs of max(0, estimate - footprint)
fits  = memory is not short, estimate <= room, and all cores in use + its cores <= limit
```

1. Start the head of the queue while it fits.
2. If no job is progressing, start the head, whatever its size and the pressure. Waiting would not help.
3. A known job of at most RAM/64 starts at once while such jobs together stay under RAM/64.
4. A later job that fits may pass a blocked head in two cases. Its usual run time times 1.25 ends before the head's predicted start. Or the head's start cannot be predicted and the head has waited under 60 s.

`max(0, estimate - footprint)` holds back memory a job has yet to use. Builds measured here had reached 7 to 31 % of their peak after 2 s.

A job is **progressing** when its process tree used or waited for a processor for at least 10 % of a core, or paged in, within the last 15 s, and it has run for less than max(10 min, twice its usual time). This one rule covers four cases:

- A dev server that has booted is idle. It counts for the memory it uses and blocks nobody.
- Two jobs that wait for each other stop blocking the queue after 15 s.
- A hung job stops holding memory it never took.
- A job slowed by the person's apps still counts, because waiting for a processor is progress. himem does not add more work on top.

| Value | Rule | 16 GB, 10 cores | |
|---|---|---|---|
| First estimate | min(4 GiB, 3/16 of RAM), 3/4 of the cores | 3 GiB, 7.5 | *uncalibrated* |
| Learned estimate | 1.1 x the highest of the last five clean runs. A failed run can raise it and never lowers it. | | |
| Core limit | 1.5 x cores, or 1.0 x cores when thermal pressure is heavy | 15, or 10 | *uncalibrated* |
| Memory is short | macOS pressure level is not normal, or swap grew 256 MB in 20 s. Clears below 128 MB in 20 s. | | *uncalibrated* |
| Samples | 0.25, 0.5, and 1 s after a start, then every 2 s. Every 30 s when all jobs are idle and none waits. | | |

Agent commands run through `taskpolicy -c utility`. In a short test with every core busy, a foreground probe's 99th percentile wake-up delay fell from 5.05 ms to 0.50 ms, and the background work lost 4.3 % of its throughput. The person's own heavy work can slow an agent command by over 90 %. `himem status` reports that as slow, not stuck.

## What agents see

A command that starts at once prints nothing. Otherwise himem writes to stderr.

```
himem: NOT STARTED YET: `cargo test` is queued. Other agents' commands are using the memory it needs.
himem: Position 1 of 2. It needs about 3.2 GB, and 1.2 GB is free for agent work. Expected start: in about 1m40s.
himem: Running now: `pnpm build` in web (1m10s), `xcodebuild test` in App (40s).
himem: It starts by itself when there is room. Keep it running and wait. Do not cancel it or start a second copy.
himem: If your tool stops it before a "starting" line appears, nothing was run. Run it again within 10 minutes and it keeps its place.
```

The reason is one of these:

- `Other agents' commands are using the memory it needs.`
- `Other apps on this Mac are using the memory it needs.`
- `Other agents' commands are using all processor cores.`
- `The Mac is hot, so fewer commands run at once.`
- `macOS reports that memory is short.`
- `A command that asked earlier gets the next free memory.`

Later lines:

| When | Text |
|---|---|
| Position changed, or every 30 s | ``himem: still queued after 1m30s: `cargo test`, position 1 of 2. Expected start: in about 40s.`` |
| Started after a wait | ``himem: starting `cargo test` now, after 2m5s in the queue. The output below is its own.`` |
| Started by rule 2 while memory is short | ``himem: starting `cargo test` now. Memory is short, but no other agent command is running, so waiting would not help. It may be slow.`` |
| Started while other work fills the processor | ``himem: starting `cargo test` now. Other work is using most of the processor, so it may be slow. `himem status` shows whether it is making progress.`` |
| Stopped by a signal while queued | ``himem: stopped while still queued. `cargo test` never started, so this is not a failure of the command.`` |
| himem cannot schedule | `himem: the scheduler is not answering, so this command runs now, unscheduled. The command itself is not affected.` |

Rules for every message:

- himem gives a time only when each running job it depends on has a history. Otherwise it says why the time is not known.
- No message holds a phrase that Codex reads as a sandbox denial. A test checks this.
- Command text loses control characters, stops at 60 characters, and shows `...` for a value after `=`.
- himem never exits by itself while a command waits, and never invents an exit code. A shim stopped by signal *n* exits with 128 + *n*.

stderr can be hidden by a pipe, so two other channels exist. `himem status` works in every sandbox. A short text at session start tells the agent that himem is in the path and names `himem status`.

A running command cannot receive a new message, because no himem code remains in it. An agent learns that a job is slow from `himem status`.

## Getting into the path

himem uses `PATH` shims and never rewrites a command. Rewriting let a denied command run in Claude Code, and broke allow rules in Codex.

| Agent | Path | Session text |
|---|---|---|
| Claude Code | A `SessionStart` hook appends an `export PATH` line to `$CLAUDE_ENV_FILE` | The same hook, and `SubagentStart` |
| Codex, OpenCode | One guarded line in `~/.zshenv` and `~/.zlogin` | A marked block in `~/.codex/AGENTS.md` |

The guarded line acts only when an agent's variable is set and the shell is not interactive, so the person's terminal is unchanged. Hooks end in `|| exit 0`, because a Go panic exits with 2, which agents read as a block.

These bypass himem: absolute paths, `xcrun xcodebuild`, `env -i`, `node_modules/.bin/x` by path, `zsh -lc` inside Claude Code for tools in `/etc/paths`, and `/bin/bash` in Codex. Their memory still counts.

## Modules

```
main.go             picks shim, daemon, or subcommand from argv
internal/sched      Decide, estimates, and their types. Pure. Standard library only.
internal/state      the shape of state.json, shared by the daemon and its readers
internal/mac        everything read from macOS
internal/caller     announce, listen, exec, and the table of managed commands
internal/daemon     event loop, state, history, and message text
internal/setup      install, uninstall, doctor, hooks
internal/top        dashboard, drawn from state.json
```

himem has one dependency, `golang.org/x/sys`, and builds without cgo.

## Not in version 1

- **Stopping or pausing a job for memory.** Pausing frees no memory and breaks test timeouts. Other tools stopped valid runs.
- **Changing `-j` or other flags.** That changes the agent's command.
- **Settings, priorities, and per-agent shares.** No evidence yet that anyone needs them. `HIMEM=off` skips the queue.
- **Gemini CLI, bash shells, Intel Macs, and Linux.** No tested way in.
