# Install

`himem install` puts himem in the path of the agents, `himem doctor` checks it, and `himem uninstall` gives every file back. The home folder of a lab is a git repository with one commit from before the install, so `git diff` shows every change to the person's files.

## Sub-features

- `install-files`: install adds himem's entries to the person's files and keeps what was there.
- `install-again`: a second install changes nothing.
- `doctor-ok` and `doctor-fail`: doctor names each fault and its cure.
- `install-repair`: install repairs what doctor names.
- `uninstall-exact`: uninstall gives back every file that nobody changed, byte for byte.
- `uninstall-edited`: a file that the person edited since keeps the edit.
- `setup-saves`: a save that races with install, upgrade or uninstall survives, even when setup stops.
- `uninstall-waiting`: a waiting command runs when a person uninstalls himem.
- `version`: `himem version` and `himem --version` say which himem it is.
- `install-script`: `install.sh` installs himem, updates it, and checks the setup. It uses colour only on a terminal.

## How to get to it (user POV)

- `./himem install` from a build, or `~/.himem/bin/himem install` later.
- `~/.himem/bin/himem doctor`.
- `~/.himem/bin/himem uninstall`.
- `~/.himem/bin/himem version`.
- `curl -fsSL https://raw.githubusercontent.com/Junnyyy/himem/main/install.sh | bash`.

## Driving it with the lab

Preconditions: a new lab. The build that `up` installed is at `~/../himem` of the lab.

- **Entries.** `up` ran the install as run 2. Run `$LAB run person 'cd; git status --short; git diff'`. It shows changes in `.claude/settings.json`, `.codex/AGENTS.md`, and `.zshenv`, and new entries `.himem/`, `.zlogin`, and `Library/`. The text that was there before is still there.
- **Version.** Run `$LAB run person '~/.himem/bin/himem version; ~/.himem/bin/himem --version'`. Both print `(devel)`, because the lab builds without the version of git.
- **Again.** Run `$LAB run person '~/.himem/bin/himem install'`. It says `himem is already installed. Nothing changed.`
- **Fault.** Run `$LAB run person 'rm ~/.himem/bin/make; ~/.himem/bin/himem doctor'`. One line is `FAIL  no shim for make`, with the command that repairs it, and the exit is 1.
- **Repair.** Run `$LAB run person '~/.himem/bin/himem install; ~/.himem/bin/himem doctor'`. Install says `Added shims`, every line of doctor starts with `ok`, and the exit is 0.
- **Queue.** Run `$LAB start codex 'make hold'`, then `$LAB start codex 'make quick-last'`. The second one waits.
- **Uninstall.** Run `$LAB run person '~/.himem/bin/himem uninstall'`. It names each file, and its last line begins with `himem is removed.`
- **Waiting command.** Run `$LAB wait RUN` for `make quick-last`. It says `without scheduling` and then `quick-last ran`, with exit 0.
- **Exact.** Run `$LAB run person 'cd; git status --short; ls -d .himem; launchctl print gui/$(id -u)/dev.himem.lab.NAME; echo "launchctl $?"'`. Stdout is only `launchctl 113`. `git status` found no change, there is no `.himem`, and launchd does not know the job.
- **New install.** Run `$LAB run person '~/../himem install; ~/.himem/bin/himem doctor'`. Every line of doctor starts with `ok`.
- **Edited file.** Run `$LAB run person 'echo "# mine, later" >> ~/.zshenv; ~/.himem/bin/himem uninstall; cd; git status --short; git diff'`. The only change is the added line `# mine, later` in `.zshenv`.
- **Proof.** Quote the output of **Exact** and the diff of **Edited file**.

## Saving during setup

Run `go run ./tools/checksaves` at the repository root. The [setup-saves skill](../../../../.agents/skills/setup-saves/SKILL.md) places an editor save at each watched file operation in a temporary home. A pass needs all six cases, zero lost saves and exit 0. The lab's edited file checks a change between runs.

## Driving the install script

Do not run `install.sh` yourself, because it installs into the real `~/.himem`. The lab cannot serve a release. Use the tests of the script instead. They give it a home folder of its own and a release from a server on this Mac.

- **Both runs.** Run `go test -count=1 -v -run TestScriptInstallsTheRealHimem .`. The log shows two runs. The first one says `Ready  Start a new agent session.` The second one says `is the latest version` and `Nothing changed`.
- **Other cases.** Run `go test -count=1 -run Script .`. The tests cover an update, a wrong checksum, a failed install, a failed check, a link in place of `~/.himem`, and the colours.

## Gotchas

- After the first uninstall, `make hold` no longer makes others wait, because himem forgot what it had learned. Take a new lab for a queue.
- `$LAB check` fails while himem is not installed. That is correct.
- `make hold` outlives the uninstall. `$LAB down` stops it.
