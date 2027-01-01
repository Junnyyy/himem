---
name: setup-saves
description: Check whether an editor can lose a save during himem install, upgrade, or uninstall. Use when changing how internal/setup reads, replaces, or removes a person's files.
---

# Check a save during setup

The last `model` an editor saves in Claude's `settings.json` must survive setup, even if setup stops.
Losing the save can silently restore an old setting or delete the file.

On macOS, use Go 1.27.5 as in `go.mod`. Run the check from the repository root.

```sh
go run ./tools/checksaves
```

The command uses temporary homes and a fake launchd service. It runs separately from `tools/check`.
Read the subtest names, each failed step, and the final count. A pass requires exit 0, all six cases, and zero lost saves. At the sync commit the check covers 116 single-save positions and 10 additional recovery sequences.

## What the check covers

[The runner](../../../tools/checksaves/main.go) uses a Go test overlay to add a callback to temporary copies of `internal/setup/file.go` and `internal/setup/edit.go`.
[The test](../../../tools/checksaves/testdata/saves_test.go) runs the real `Install` or `Uninstall` with the real file operations.

- Before the first install, the `.claude` folder exists. Its settings file is absent or holds `{"model":"old"}`. Each starting state covers a fresh install, an upgrade from the `older` fixture, and an uninstall.
- Each case records the calls on the settings path without a save. A rename counts once whether the path is the source or the destination. The control checks the read, writes, minimum position count and final hooks or restored file.
- Each position gets a fresh home. The editor renames a file containing `{"model":"saved"}` onto the settings path before the next call or after setup returns. All calls through that position must match the control.
- Six positions move an existing file. The test replays each of them with a second save (`"second"`) just before the first recovery rename. For the four replacements, it also tries a third save (`"third"`) just before the next exchange. Only renames in `finishSwap` count as recovery. Missing a planned save means the replay is incomplete and fails the check.
- The bound covers calls that `instrumentCalls` watches on the settings path in those two files. It excludes saves inside a call, writes in place, changes to the temporary name, links, crashes, other paths, other JSON values and other sequences of saves.

## Judge a failure

A save can land after `holds` checks the file and before `swap` changes the name. The change must preserve the editor's value and report the conflict.

- For creation, `RENAME_EXCL` must stop if the editor created the file first.
- For replacement, `RENAME_SWAP` puts the previous file at the temporary name. For removal, `RENAME_EXCL` moves the file to that name.
- `finishSwap` checks the file it moved. On a conflict it restores the editor's file. Another save can race with that recovery. The newest value must stay at the settings path in these runs. When a restore is blocked, check both paths named in the error. The setup tests cover that case separately.

`uninstall/initially_absent` means himem created the file. Upgrade can write twice, once to remove old hooks and once to add new ones.

If coverage falls or the overlay, control run or replay fails, treat the check as incomplete. Check the changed calls and fixture first. Report any lost values even if setup also returned an error. For a lost value, trace the named step and the following renames. Keep the check failing until the loss is fixed.

## Keep the check in sync

Compare the working tree with the sync commit below. Look for new paths that can write the file, including untracked files.

```sh
git diff a77e8badaf767e3475a3fc66f3ddca7a9dc2d574 -- go.mod go.sum 'internal/setup/*.go'
git status --short -- internal/setup
```

All paths below are under `internal/setup`.

| File | Code to compare |
|---|---|
| `file.go` | `read`, `editable`, `leadsTo`, `holds`, `swap`, `finishSwap`, `changedFile`, `fileError`, `shownPath`, `nameStrays`, and the calls that `instrumentCalls` watches |
| `setup.go` | `Config.short` |
| `install.go`, `uninstall.go` | `Install`, `installer.add`, `installer.plan`, `installer.apply`, `installer.saveRecord`, `Uninstall` |
| `edit.go`, `record.go` | `claudeFile`, `Config.plan`, `takeOut`, `clean`, `nameLeft`, `loadRecord`, `record.set` |
| `claude.go` | `currentHooks`, `addHooks`, `cutHooks` |
| `install_test.go` | `newMac`, `mac.launchctl`, `mac.age`, `older` |

If a call moves or splits, update the overlay and the control writes to match the code. Check the recovery labels in `instrumentCalls` if `finishSwap` changes.

Compare each call site, its arguments and its caller even if the count holds. For example, `editable` calls `unix.Access` on the same path for both `unix.W_OK` and `deleteOK`. The two calls share a line and a label, but each needs its own save position. Update each `minPositions` only after accounting for every changed position. Change the property only if [the promise](../../../docs/design.md#editing-settings) changes intentionally.

Test the check in a scratch copy. Run the command after each change and undo the change before the next run.

1. In the creation branch of `swap`, replace `unix.RENAME_EXCL` with `0`. Expect a lost save in `install/initially_absent`.
2. In `finishSwap`, discard the file at `temp` on a mismatch. Expect the old model after replacement and a missing file after removal. All ten recovery sequences should be incomplete.
3. Stop the recovery loop after two exchanges. Expect `"second"` instead of `"third"` on the four replacement sequences.

Run the unchanged code again. Check that the original counts return with zero losses.

Move the sync commit forward only after checking the code at that commit, the bounds, and the rerun. For changes that skipped this check, use `/maintain-formal-verification-skill`.
