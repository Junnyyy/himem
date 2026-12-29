<img src="assets/icon.svg" width="64" height="64" alt="">

# himem

himem queues the heavy commands that coding agents run on your Mac, and starts each one when there is memory for it.

Four agents that each start an Xcode build can use more memory than a Mac has. macOS then swaps, and everything slows down, your own apps included. With himem, the builds that fit run together and the others wait. Nobody has to change how they work: the agent still types `cargo test`.

himem is for Apple silicon Macs. It works with Claude Code and Codex, and with OpenCode when its shell is zsh.

## Install

You need Go 1.27.5 or later.

```sh
git clone https://github.com/Junnyyy/himem && cd himem
go build -trimpath -o himem . && ./himem install
```

Start a new agent session. himem has no settings.

- `himem doctor` checks the installation and says how to repair it.
- `himem uninstall` puts every file back as it was.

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

`himem top` shows the machine, the running commands, and the queue. `himem status` prints the same as text, and `himem status --json` as JSON.

## How it decides

himem remembers the memory, processor time, and duration of each command in each project. A command starts when its highest recent peak fits in the memory that is free now. Free memory already reflects your own apps, so they come first.

- If nothing else is running, the command starts, whatever its size. Waiting would not help.
- Agent sessions take turns, so one session with ten builds does not hold up the others.
- A small command starts at once, and a short one may pass a large one that has to wait.
- Agent commands run at utility priority, so macOS gives your apps the processor first.

himem never pauses, slows, or stops a running command. [How himem works](docs/design.md) explains each rule and what the simulation says about it, including where a fixed limit of two commands would finish more work.

## What it does not catch

- Tools that are started by path, such as `./gradlew`, `node_modules/.bin/vitest`, and `python -m pytest`. himem counts their memory and cannot queue them.
- Commands that you type in your own terminal.
- Memory that a command needs beyond its history. himem cannot take memory back from a running command.

## Development

```sh
go test -race -short ./... && go test ./...
```

himem uses one module outside the standard library, `golang.org/x/sys`. A test fails when another one appears.
