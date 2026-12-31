# Changing the lab

`.claude/skills/verify` tells agents how to use the lab. Change it in the same commit as a command of the lab.

- himem takes the outermost process with the name of an agent for the session. Your own agent is above everything that you start. A run therefore waits until launchd is its parent before it starts the shell. Without that wait, all runs belong to your session, and only sometimes, because it is a race.
- `pretendThatHoldNeedsMoreThanThisMacHas` raises the record of `make hold`, and not the one of its family. himem expects a new target of `make` to need what the family needs.
- `make hold` has to keep a tenth of a core busy. himem starts the next command after 15 s if nothing that runs makes progress.
- `script` of macOS makes a terminal without a size, so `top` sets the size with `stty` before it starts himem.
- The environment of a run starts empty. `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, or `ZDOTDIR` of the caller would lead `himem install` to the real files of the person.
- The daemon keeps its history in memory and writes over the file, so `makeHoldBlockOthers` stops it before the edit.
- The process that acts as an agent stays until everything in its process group has ended. While it lives, `down` can tell by its number and start time that the group is still the one of the run.
- Each lab has its own memory of earlier commands. An early version of the feature map shared one lab, and the second journey then failed: himem had learned that `make hold` takes 6 s.
- `up` makes the whole lab in the folder of the evidence and then moves it into place. A lab that exists therefore always has the command that removes it.
- `start` shares a lock on the folder of the lab, and the process that acts as an agent inherits it until it has written `process`. `down` takes the lock alone. Without it, a run that began during `down` outlived the lab.
- `down` changes no file that has another name outside the lab, through a symbolic link or as a hard link. It can be a real file of the person.
- `down` looks for escaped processes before it uninstalls himem, so a lab that it refuses to remove still works. After that it writes `leaving`, and no run can begin: without himem, the shell would find the real `make`.
