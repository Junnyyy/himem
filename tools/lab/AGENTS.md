# Changing the lab

`.claude/skills/verify` tells agents how to use the lab. Change it in the same commit as a command of the lab.

- himem identifies a session by the outermost process that has the name of an agent. Your own agent is above everything that you start. A run therefore waits until launchd is its parent before it starts the shell. Without that wait, some runs belong to your session. Which ones they are changes from time to time, because it is a race.
- `pretendThatHoldNeedsMoreThanThisMacHas` raises the record of `make hold` and leaves the record of its family alone. himem expects a new target of `make` to need what the family needs.
- `make hold` has to keep a tenth of a core busy. himem starts the next command after 15 s if nothing that runs makes progress.
- `script` of macOS makes a terminal without a size, so `top` sets the size with `stty` before it starts himem.
- A run does not inherit the environment of its caller. The `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, or `ZDOTDIR` of the caller would lead `himem install` to the real files of the person.
- The daemon keeps its history in memory and overwrites `history.json`. `makeHoldBlockOthers` therefore stops the daemon before it edits the file.
- The process that acts as an agent stays until everything in its process group has ended. While that process lives, its number and start time prove to `down` that the group belongs to the run.
- Each lab has its own memory of earlier commands. An early version of the feature map shared one lab, and the second journey then failed, because himem had learned that `make hold` takes 6 s.
- `up` makes the whole lab in its evidence folder and then moves it into place. You can therefore kill `up` at any moment, and a lab that exists always has the command that removes it.
- `start` takes a shared lock on the folder of the lab. The process that acts as an agent inherits the lock, and closes it after it has written `process`. `down` takes the same lock exclusively. Before the lab had this lock, a run that began during `down` outlived the lab.
- Before `down` removes the lab, it unlocks the files in it. It does not follow symbolic links, and it skips every file that has a second hard link. Either one can lead to a real file of the person.
- `down` looks for escaped processes before it uninstalls himem, so a lab that it refuses to remove still works. `down` then writes the file `leaving`, and no run can begin after that. Without himem, the shell of a run would find the real `make`.
