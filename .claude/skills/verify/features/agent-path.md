# Agent path

Commands of a coding agent find himem's shims first. The terminal of a person does not. Only heavy subcommands go through the queue.

## Sub-features

- `path-agent`: Claude Code, Codex, and OpenCode get the shim and the `himem` command.
- `path-person`: a person gets the real tool.
- `path-text`: Claude Code and Codex learn at the start of a session what himem's messages mean.
- `path-light`: a question to a tool, such as `make -n`, does not wait.
- `path-off`: `HIMEM=off` skips the queue once.

## How to get to it (user POV)

- Claude Code gets it from the `SessionStart` hook in `~/.claude/settings.json`.
- Codex and OpenCode get it from `~/.zshenv` and `~/.zlogin`.
- Codex also reads the himem block in `~/.codex/AGENTS.md`.

## Driving it with the lab

Preconditions: a new lab.

- **Each agent.** Run `$LAB run claude 'whence -p make himem'`, and the same as `codex` and as `opencode`. Each prints two paths in `~/.himem/bin` of the lab.
- **Person.** Run `$LAB run person 'whence -p make himem'`. It prints `/usr/bin/make` only, and the exit is 1.
- **Session text.** Read `~/Library/Caches/himem-lab/NAME/evidence/RUN/session-text`, where `RUN` is the number of the `claude` run. It is JSON for `SessionStart`, and its text explains `himem status`. Run `$LAB run person 'cat ~/.codex/AGENTS.md'`. The same advice stands between `himem:begin` and `himem:end`.
- **Fill the Mac.** Run `$LAB start codex 'make hold'`.
- **Light.** Run `$LAB run claude 'make -n quick-light; make --version'`. Both answer at once, without a notice.
- **Off.** Run `$LAB run claude 'HIMEM=off make quick-off'`. It prints `quick-off ran` at once, without a notice.
- **On.** Run `$LAB start claude 'make quick-on'`. It says `NOT STARTED YET`, which shows that the two steps above did skip a queue.
- **Release.** Run `$LAB run person 'rm holding'` and `$LAB wait RUN` for `make quick-on`.
- **Proof.** Run `$LAB run person '~/.himem/bin/himem status'`. It lists `make quick-on` under `FINISHED`, and neither `quick-light` nor `quick-off`.

## Gotchas

- `codex` uses a login shell, so the folders of `/etc/paths` and `/etc/paths.d` come into its path. A tool that is found there has no shim in the lab.
- A Claude session gets its path when it starts. Each `$LAB run claude` is a new session, so it sees a change of the hooks at once. A real session does not.
