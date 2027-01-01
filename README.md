<img src="assets/icon.svg" width="64" height="64" alt="">

# himem

himem queues builds, tests, and installs when several coding agents share a Mac. If four agents start Xcode builds at once, himem runs the ones it expects to fit in memory. The others wait and start automatically.

Agents still run commands like `cargo test`. Commands you type in your own terminal skip the queue.

<img src="assets/top.svg" alt="himem top shows three commands running and two waiting. The next build needs 3.4 GB, but only 2.7 GB is free.">

## Install or update

Use an Apple silicon Mac with Claude Code, Codex, or OpenCode. Codex and OpenCode need zsh to find himem.

```sh
curl -fsSL https://raw.githubusercontent.com/Junnyyy/himem/main/install.sh | bash
```

The installer downloads the latest release and checks that your agents can find it. When it says `Ready`, start a new agent session. Run the same command to update or repair himem.

To verify that the installed binary came from the [release workflow on `main`](docs/design.md#how-a-release-is-made), use [GitHub CLI 2.102.0](https://github.com/cli/cli/releases/tag/v2.102.0) or later.

```sh
gh attestation verify ~/.himem/bin/himem --repo Junnyyy/himem --source-ref refs/heads/main \
	--signer-workflow Junnyyy/himem/.github/workflows/release.yml
```

### Build from source

With [Go](https://go.dev/dl/) 1.27.5 or later, you can install your own build.

```sh
git clone https://github.com/Junnyyy/himem && cd himem
go build -trimpath -o himem . && ./himem install
```

Start a new agent session after installation.

## Watch the queue

In your terminal, run `~/.himem/bin/himem top`. Press `?` for help or `q` to quit. Agents can run `himem` by name. To use the same commands in your terminal, run `alias himem=~/.himem/bin/himem`.

| Command | What it shows |
|---|---|
| `himem status` | What each command is waiting for, what is running, and how recent commands ended. When apps hold a command back, it names the largest. |
| `himem status --json` | The full lists for scripts. Check `current` before using a snapshot. |
| `himem doctor` | Installation checks and repair instructions |
| `himem report` | A [report to review before sharing](BETA.md#send-feedback). It stays on your Mac. |

A command that starts immediately prints its usual output. If it has to wait, himem writes to stderr.

```
himem: NOT STARTED YET: `cargo test` is queued, position 2 of 3 for now. Other agent commands hold the memory it needs, or will need it.
himem: Expected start: in about 1m40s. It starts by itself, so keep it running and do not start a second copy. Details: himem status
himem: If it is stopped before a line that says "starting", it did nothing and is safe to run again.
```

Wait time counts toward the agent's timeout. Once the command starts, the agent gets the tool's output and exit status. If a command merges stderr and stdout into one pipe, as in `cargo test 2>&1 | head`, himem suppresses queue messages. Use `himem status` to check on it.

## Which commands wait?

himem estimates memory and CPU use from earlier runs in the same project. Sessions take turns. If one agent submits ten builds, another agent can get a turn before all ten start. A short test can pass a build that needs more memory.

himem runs scheduled commands at utility priority to leave CPU time for your apps.

A command can still use more memory than expected. If waiting won't free enough memory, himem can start a build even when memory is short. It never pauses or kills running commands.

Tools started by path, such as `./gradlew`, bypass the queue. So does `python -m pytest`. Their memory use still counts. To bypass the queue once, run `HIMEM=off cargo test`.

See [how himem schedules commands](docs/design.md#admission) and [what it costs and where it misses its targets](docs/design.md#targets).

## Uninstall

Uninstalling deletes the command history and lets queued commands run immediately.

```sh
~/.himem/bin/himem uninstall
```

himem restores unchanged files byte for byte. If you've edited a file, it removes only the entries it can identify and lists any that need your attention.

## Development

Follow the [contributor instructions](AGENTS.md) and run `go run ./tools/check` before committing.
