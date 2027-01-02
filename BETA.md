# Test the himem beta

Use your coding agents as usual for two or three days, then send a report. Runs with several agents building or testing at once tell us the most.

## Install

You need an invitation to the repository, a Mac with Apple silicon, and [Go](https://go.dev/dl/) 1.27.5 or later. Use Claude Code, Codex, or OpenCode. Codex and OpenCode need zsh. We've tested himem on macOS 27. If you run an older version, mention it in your feedback.

1. [Build and install himem from source](README.md#build-from-source).
2. Run `~/.himem/bin/himem doctor`. Follow the instructions on any `FAIL` line and check again.
3. Open a new agent session. To watch the queue, run `~/.himem/bin/himem top` in Terminal.

Queued commands start automatically. A new command may wait longer the first time because himem has no record of its memory use.

## Send feedback

himem keeps about 2,000 recent commands on your Mac. Send a report sooner if your Mac slows down, gets hot, runs out of memory, or restarts by itself. After a restart, the report lists the commands that were running or waiting when himem last looked. Also report long waits, retries, or a command that works only when you bypass the queue with `HIMEM=off`.

1. Save the report and show it in Finder. If your shell starts slowly, this can take a minute.

	```sh
	~/.himem/bin/himem report > ~/Desktop/himem-report.txt && open -R ~/Desktop/himem-report.txt
	```

2. Before you share it, check the command names under `COMMANDS` and the rest of the file for private text. Replace each private word with `REMOVED` everywhere it occurs. A password or token typed as a plain argument can appear in the report. If you ask an agent to check the file, choose one you trust with its contents and review the result yourself.
3. Send only `himem-report.txt` to the person who invited you. Never send `~/.himem`. Its `installed.json` contains copies of settings files that may hold secrets.
4. If something went wrong, add the approximate time and what you noticed. For example, "On Tuesday around 15:00 the Mac got hot and my agent gave up on a build."

The report can't tell us how responsive your Mac felt or what the agent said. If himem didn't answer, the command may have run without a log entry.

### What you share

himem prints a plain text report. It never uploads it.

| Included | Omitted |
|---|---|
| The tool and leading arguments, which can name projects or scripts | Flags, URLs, and arguments after them |
| The agent, its session number, process ID, times, wait reason, memory use, and exit status | Command output, source code, and the working directory field |
| Mac model, memory, macOS version, when the Mac last started, and installation checks that name settings files | Settings file contents, apart from a setting name in an error |

We use a [filtered copy](docs/design.md#what-happens-to-a-report) for analysis. The original keeps the words you sent until we delete it. Both files stay out of Git.

## Update your build

Quit agent sessions and their development servers. Wait five minutes for the daemon to exit. In your clone, run the following command.

```sh
git pull && go build -trimpath -o himem . && ./himem install
```

Start new agent sessions. The update keeps your command history.

## Uninstall

[Save a final report](#send-feedback) before you [uninstall himem](README.md#uninstall). Uninstalling deletes the history.
