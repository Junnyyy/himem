# Install

Compare the lab home with its Git commit from before installation. Use the diff to check both the installer and the uninstaller.

## Sub-features

- `install-files` preserves existing settings when it adds himem.
- `install-again` leaves an up-to-date installation unchanged.
- `doctor-ok` and `doctor-fail` check a working installation and a missing shim.
- `install-repair` replaces the missing shim.
- `uninstall-exact` restores untouched files byte for byte.
- `uninstall-edited` preserves later edits.
- `setup-saves` checks saves during install, upgrade, and uninstall.
- `install-paths` checks that a user can find a file named in an error.
- `uninstall-waiting` releases queued commands.
- `version` checks both ways to print the version.
- `install-script` checks installation, updates, integrity checks, and terminal colours.

## How to get to it (user POV)

Run `./himem install` from a build or use the [release installer](../../../../README.md#install-or-update). After installation, use `~/.himem/bin/himem` with `install`, `doctor`, `version`, or `uninstall`.

## Driving it with the lab

1. Run `$LAB run person 'cd; git status --short; git diff'`. Check that `.claude/settings.json`, `.codex/AGENTS.md`, and `.zshenv` keep their original text. Expect new entries for `.himem/`, `.zlogin`, and `Library/`.
2. Run `$LAB run person '~/.himem/bin/himem version; ~/.himem/bin/himem --version'`. Both should print `(devel)`.
3. Run `$LAB run person '~/.himem/bin/himem install'`. Expect `himem is already installed. Nothing changed.`
4. Run `$LAB run person 'rm ~/.himem/bin/make; ~/.himem/bin/himem doctor'`. Look for `FAIL  no shim for make`, a repair command, and exit 1.
5. Run `$LAB run person '~/.himem/bin/himem install; ~/.himem/bin/himem doctor'`. Expect `Added shims`, an `ok` for every check, and exit 0.
6. Run `$LAB start codex 'make hold'`, then `$LAB start codex 'make quick-last'`. Check that the second command waits.
7. Run `$LAB run person '~/.himem/bin/himem uninstall'`. Look for the affected files and `himem is removed.`
8. Run `$LAB wait RUN` for `make quick-last`. Expect `without scheduling`, then `quick-last ran` and exit 0.
9. Replace `NAME` with the lab name. Run `$LAB run person 'cd; git status --short; ls -d .himem; launchctl print gui/$(id -u)/dev.himem.lab.NAME; echo "launchctl $?"'`. Stdout should contain only `launchctl 113`. Git should see no changes, and both the directory and launchd job should be gone.
10. Run `$LAB run person '~/../himem install; ~/.himem/bin/himem doctor'`. Check that every line from doctor starts with `ok`.
11. Run `$LAB run person 'echo "# mine, later" >> ~/.zshenv; ~/.himem/bin/himem uninstall; cd; git status --short; git diff'`. The only change should be `# mine, later` in `.zshenv`.

Quote the removal check from step 9 and the diff from step 11.

### Saving during setup

Run `go run ./tools/checksaves` at the repository root. The [setup-saves skill](../../../../.agents/skills/setup-saves/SKILL.md) places an editor save at each watched file operation in a temporary home. A pass needs all six cases, zero lost saves, and exit 0. Step 11 checks a change between runs.

For `install-paths`, run `go test -count=1 -run 'TestInstallNamesCompletedStepsWithoutADenial|TestSwapNamesTheFileItCouldNotRemove|TestUninstallWaitsForALinkedFolder' ./internal/setup`. Check that install names the files, uninstall names a broken link and keeps the record for a retry, and zsh reads the recovery path with `RC_QUOTES` both on and off.

### Test the install script

Running `install.sh` directly would change your real home. Use the script tests, which serve a release locally and install it in a temporary home.

- Run `go test -count=1 -v -run TestScriptInstallsTheRealHimem .`. Look for `Ready  Start a new agent session.` on the first run and `is the latest version` and `Nothing changed` on the second.
- Run `go test -count=1 -run Script .` for updates, checksum mismatches, failed installs and checks, symlinks, and colour output.

## Gotchas

- `make hold` keeps running after uninstall. `$LAB down` stops it.
- Uninstall erases learned estimates. Use a new lab for another queue test.
- Expect `$LAB check` to fail while himem is uninstalled.
