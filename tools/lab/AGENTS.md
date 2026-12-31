# Changing the lab

`.claude/skills/verify` tells agents how to use the lab. Change it in the same commit as a command of the lab.

- himem takes the outermost process with the name of an agent for the session. Your own agent is above everything that you start. A run therefore waits until launchd is its parent before it starts the shell. Without that wait, all runs belong to your session, and only sometimes, because it is a race.
- `teach` raises the record of `make hold`, and not the one of its family. himem expects a new target of `make` to need what the family needs.
- `make hold` has to keep a tenth of a core busy. himem starts the next command after 15 s if nothing that runs makes progress.
- `script` of macOS makes a terminal without a size, so `top` sets the size with `stty` before it starts himem.
- The environment of a run starts empty. `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, or `ZDOTDIR` of the caller would lead `himem install` to the real files of the person.
