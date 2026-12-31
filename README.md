<img src="assets/icon.svg" width="64" height="64" alt="">

# himem

himem queues the heavy commands that coding agents run on your Mac, and starts each one when there is memory for it.

Four agents that each start an Xcode build can use more memory than a Mac has. macOS then swaps, and everything slows down, your own apps included. With himem, the builds that fit run together and the others wait. Nobody has to change how they work: the agent still types `cargo test`.

himem is for Apple silicon Macs. It works with Claude Code and Codex, and with OpenCode when its shell is zsh.

<img src="assets/top.svg" alt="The screen of himem top, with example data. A bar shows that apps have 7.7 GB of memory, agents 3.0 GB, and that 2.7 GB is free. Three commands run, and two wait.">

## Install

Run this on a Mac with Apple silicon:

```sh
curl -fsSL https://raw.githubusercontent.com/Junnyyy/himem/main/install.sh | bash
```

The script installs the latest release and checks that your agents find himem. To update himem or repeat the checks, run the same command again.

To check that the himem on your Mac came from this repository, use the [GitHub CLI](https://cli.github.com), version 2.102.0 or later. An older version also accepts some other workflows and branches.

```sh
gh attestation verify ~/.himem/bin/himem --repo Junnyyy/himem --source-ref refs/heads/main \
  --signer-workflow Junnyyy/himem/.github/workflows/release.yml
```

[How a release is made](docs/design.md#how-a-release-is-made) says what this proves.

To build from source instead, you need Go 1.27.5 or later:

```sh
git clone https://github.com/Junnyyy/himem && cd himem
go build -trimpath -o himem . && ./himem install
```

Start a new agent session. himem has no settings.

Agents have `himem` in their path, and your own terminal is left as it is. To use the commands below, type `~/.himem/bin/himem`, or make an alias:

```sh
echo 'alias himem=~/.himem/bin/himem' >> ~/.zshrc
```

- `himem doctor` checks the installation and says how to repair it.
- `himem report` prints what to send when something seems wrong. It sends nothing. [Testing the beta](BETA.md) says how to use it.
- `himem uninstall` puts every file back as it was. If you have edited a file since, only what himem added goes.

## What an agent sees

A command that can start at once runs as usual, with nothing added to its output. A command that has to wait says so:

```
himem: NOT STARTED YET: `cargo test` is queued, position 2 of 3 for now. Other agent commands hold the memory it needs, or will need it.
himem: Expected start: in about 1m40s. It starts by itself, so keep it running and do not start a second copy. Details: himem status
himem: If it is stopped before a line that says "starting", it did nothing and is safe to run again.
```

Another line says when the command starts. From then on the process is the real tool, so its output, exit code, and signals are its own.

himem prints nothing when stdout and stderr go to the same pipe, as in `cargo test 2>&1 | head`, because the line would replace output that the agent asked for. `himem status` shows those commands too.

`HIMEM=off cargo test` skips the queue once.

## What you see

`himem top` shows who has the memory, what runs, and what waits. Press `?` for help. `himem status` prints more detail as text, and `himem status --json` as JSON.

## How it decides

himem remembers the memory, processor time, and duration of each command in each project. A command starts when its highest recent peak fits in the memory that is free now. Free memory already reflects your own apps, so they come first.

- If nothing else is running, the command starts, whatever its size. Waiting would not help.
- If waiting for the running commands would no longer help, the next one starts even when memory is short.
- Agent sessions take turns, so one session with ten builds does not hold up the others.
- A small command starts at once, and a short one may pass a large one that has to wait.
- Agent commands run at utility priority, so macOS gives your apps the processor first.

himem never pauses, slows, or stops a running command. [How himem works](docs/design.md) explains each rule and what the simulation says about it, including where a fixed limit of two commands would finish more work.

## What it does not catch

- Tools that are started by path, such as `./gradlew`, `node_modules/.bin/vitest`, and `python -m pytest`. himem counts their memory and cannot queue them.
- Commands that you type in your own terminal.
- Memory that a command needs beyond its history. himem cannot take memory back from a running command.

## What it costs, and where it falls short

The limits were set before the measurements, except the one for bursts, which [changed after the first simulation](docs/design.md#targets). The Mac was a MacBook Pro with an M5 Pro, 18 cores and 48 GB, on macOS 27.2, with its owner's apps and a development server running. The first three rows are the range of three runs.

| | Limit | Result |
|---|---|---|
| Delay of a command that need not wait, median of 300 | 10 ms | 3.8 to 3.9 ms |
| Delay of a command that himem lets through, such as `cargo --version`, median of 300 | 6 ms | 2.1 ms |
| Daemon beside 10 running commands | 0.3 % of one core, 20 MB | 0.06 to 0.07 %, 12 MB |
| Daemon with a made-up history of 2,000 commands | 20 MB | 17 MB |
| Daemon with nothing to do | gone after 5 min | gone after 301 s |
| Simulated: wait of the other sessions during a burst, 95th percentile | 60 % of that in order of arrival | 29 to 42 % |
| Simulated: commands stay within memory, first runs included | 99 % of the time | **missed in 2 of 12 mixes**: 88 % twice, when apps fill 11 of 16 GB |

`HIMEM_TARGETS=1 go test -v -run TestTargets ./internal/daemon` repeats the first three on your Mac.

These cases have not been tested:

- A fanless Mac or one with 16 GB. The numbers for 16 GB come from a simulation.
- A Mac that is really short of memory, or hot.
- Real Docker, Bazel, Gradle and Maven builds. Stand-ins took their place.

On a Mac whose memory is nearly full, commands that himem has never seen run one after another. Once himem knows what they need, those that fit run side by side.

## Development

```sh
go run ./tools/check
```

himem uses one module outside the standard library, `golang.org/x/sys`. A test fails when another one appears.
