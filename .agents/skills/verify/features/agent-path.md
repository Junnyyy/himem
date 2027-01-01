# Agent path

The shell should find himem's shims for coding agents and the original tools for an interactive user.

## Sub-features

- `path-agent` checks tool lookup for Claude Code, Codex, and OpenCode.
- `path-person` checks the user's shell.
- `path-text` checks the session instructions for Claude Code and Codex.
- `path-light` checks that tool queries run immediately.
- `path-off` checks the one-command bypass.

## How to get to it (user POV)

Claude Code runs the `SessionStart` hook in `~/.claude/settings.json`. Codex and OpenCode use `.zshenv` and `.zlogin`. Codex also reads `~/.codex/AGENTS.md`.

## Driving it with the lab

1. Run `$LAB run claude 'whence -p make himem'`. Repeat with `codex` and `opencode`. Each should print both paths under the lab's `~/.himem/bin`.
2. Run `$LAB run person 'whence -p make himem'`. Expect only `/usr/bin/make` and exit 1.
3. Read `~/Library/Caches/himem-lab/NAME/evidence/RUN/session-text` for the Claude run. The `SessionStart` JSON should explain `himem status`. Run `$LAB run person 'cat ~/.codex/AGENTS.md'` and check for the same advice between `himem:begin` and `himem:end`.
4. Run `$LAB start codex 'make hold'`.
5. Run `$LAB run claude 'make -n quick-light; make --version'`. Both commands should answer immediately without a queue notice.
6. Run `$LAB run claude 'HIMEM=off make quick-off'`. Expect `quick-off ran` without a notice.
7. Run `$LAB start claude 'make quick-on'`. Expect `NOT STARTED YET` to confirm that the queue is active.
8. Run `$LAB run person 'rm holding'`, then `$LAB wait RUN` for each pending run.
9. Run `$LAB run person '~/.himem/bin/himem status'`. Look for `make quick-on` under `FINISHED`. Neither `quick-light` nor `quick-off` should appear.

## Gotchas

- Codex starts a login shell. Its path can include tools from `/etc/paths` and `/etc/paths.d` that the lab didn't install shims for.
- Each Claude lab run starts a new session and picks up hook changes. Existing Claude sessions keep their original path.
