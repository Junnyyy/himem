# Testing the himem beta

Install himem, then use your coding agents as you always do. himem keeps its own notes on your Mac. When you are asked for feedback, or when something seems wrong, you run one command and send the file that it makes.

## What you need

- A Mac with Apple silicon. himem has only been tested on macOS 27, so tell us if yours is older.
- Claude Code or Codex. OpenCode works too, if its shell is zsh.
- [Go](https://go.dev/dl/) 1.27.5 or later.
- An invitation to this repository.

## Install

1. In Terminal, build and install himem:

   ```sh
   git clone https://github.com/Junnyyy/himem && cd himem
   go build -trimpath -o himem . && ./himem install
   ```

2. Check the installation. Every line should start with `ok`. A line that starts with `FAIL` says what to do.

   ```sh
   ~/.himem/bin/himem doctor
   ```

3. Quit your agent sessions and start new ones. An older session may not use himem, or may not know what its messages mean.

## Use your Mac as usual

There is nothing to configure, and you do not have to tell your agents about himem. Heavy days help most: several agents that build and test at once, with your own apps open.

An agent may say that a command is queued. That is himem at work, and the command starts by itself. The first runs of a command can wait longer than later ones, because himem does not know yet how much memory it needs.

To watch, run `~/.himem/bin/himem top`.

## Send feedback

You do not have to notice or write down anything. himem keeps notes on the last 2,000 heavy commands, so a report that you make on Friday still covers Tuesday.

1. Make the report. This saves it on your desktop and shows it in Finder:

   ```sh
   ~/.himem/bin/himem report > ~/Desktop/himem-report.txt && open -R ~/Desktop/himem-report.txt
   ```

   It can take up to a minute if your shell starts slowly.

   Or paste this to an agent, which then also looks for anything private:

   ```
   Run `himem report > ~/Desktop/himem-report.txt`. If you cannot write to the desktop, save it in $TMPDIR and give me the full path.
   Read the file down to the line that starts with RUNS. Tell me in two sentences what the summary says.
   Then list every command in it that seems to hold a password, a token, or a name that I may want to keep private. Offer to replace each one with REMOVED everywhere in the file, and wait for my answer.
   Do not send the file anywhere. At the end, show it to me with `open -R`.
   ```

2. Send the file to the person who invited you, in any way you like: a message, AirDrop, or email.

3. If you noticed something, add one sentence with the rough time, such as "Tuesday around 15:00 the Mac got hot".

Send a report after two or three days, and whenever one of these happens:

- The Mac lagged, got hot, or ran out of memory.
- A command waited for a long time and you do not see why.
- An agent gave up on a queued command, or called it a failure.
- A command failed that works without himem. To run one without himem, put `HIMEM=off` in front, as in `HIMEM=off cargo test`.

A report cannot show that your Mac felt slow, or what an agent said. It also misses a command that printed "without scheduling, because himem is not answering". Your sentence is the only record of these.

## What a report holds

himem has no network code. Nothing leaves your Mac unless you send it.

| In the report | Not in the report |
|---|---|
| The first words of each command, such as `pnpm test`, up to the first flag or web address. These can name a project or a script. | Flags and web addresses, and all that follows them |
| Which agent ran it and when, why it waited, the memory and time it took, its exit code, and its process number | The output of commands, and your code |
| The model of your Mac, its memory, and its macOS version | The folder that a command ran in |
| The result of `himem doctor`, which names your settings files | What is in your settings files, except the name of a setting that himem cannot read |

When your report arrives, a tool makes a copy of it for us to work with. The copy keeps the numbers and the names of common tools, and every other word is replaced. Neither your file nor the copy goes into this repository. Your file still holds your words until we delete it.

The report is plain text. A password that was typed as a plain word would be in it, so let your agent check it with the prompt above, or read the list under COMMANDS yourself. Do not send the folder `~/.himem` itself. Its file `installed.json` holds copies of your shell and agent settings, and those can hold secrets.

## Update

Quit your agent sessions and their dev servers, and wait five minutes, so that the old himem stops. Then run this in the `himem` folder that you cloned:

```sh
git pull && go build -trimpath -o himem . && ./himem install
```

Start new agent sessions. himem keeps its notes.

## Stop

Make a report first, because this deletes the notes:

```sh
~/.himem/bin/himem uninstall
```

It puts your files back as they were. If you have edited one since, only what himem added goes.
