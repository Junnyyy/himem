---
name: setup-saves
description: Check whether an editor can lose a save during himem install, upgrade, or uninstall. Use when changing how internal/setup reads, replaces, or removes a person's files.
---

# Check a save during setup

If an editor saves a new `model` in Claude's `settings.json`, that value must survive setup, even if setup stops.
Losing the save can silently restore an old setting or delete the file.

On macOS, use Go 1.27.5 as in `go.mod`. Run the check from the repository root.

```sh
go run ./tools/checksaves
```

The command uses temporary homes and a fake launchd service. It runs separately from `tools/check`.
Read the subtest names, each failed step, and the final count. A pass requires exit 0, all six cases complete, and zero lost saves.

## What the check covers

[The runner](../../../tools/checksaves/main.go) uses a Go test overlay to add a callback to temporary copies of `internal/setup/file.go` and `internal/setup/edit.go`.
[The test](../../../tools/checksaves/testdata/saves_test.go) runs the real `Install` or `Uninstall` with the real file operations.

- Before the first install, the `.claude` folder exists. Its settings file is absent or holds `{"model":"old"}`. Each starting state covers a fresh install, an upgrade from the `older` fixture, and an uninstall.
- Each case first records the calls on the settings path without a save. It checks the read, the expected writes, and the minimum number of save positions.
- The test replays every position in a fresh home. An editor renames a file containing `{"model":"saved"}` onto the path before the next call, or after setup returns. The calls up to that save must match the original sequence.
- The bound includes only calls that `instrument` watches on the settings path in those two files. The check excludes saves inside a call, in-place writes, multiple saves, links, crashes, other files, and other JSON values.

## Judge a failure

At the sync commit, setup lost 6 of 110 saves. Each failure came from the same gap.

1. `holds` reads the expected file and returns true.
2. The editor finishes saving a new file at the same path.
3. `swap` calls `os.Rename` or `os.Remove` on the path. Setup succeeds. The saved value is gone.

For example, `uninstall/initially_absent` means himem created the file. The failing `os.Remove` deletes the editor's replacement. Upgrade can write twice, once to remove old hooks and once to add new ones.

If coverage falls or the overlay, control run, or replay fails, treat the check as incomplete. Check the changed calls and the fixture first. Report any losses the replay still found.

For a lost save, trace the named operation in `swap`. If the editor can run there and the setting disappears, report the sequence even if setup also returned an error. Keep the check failing until the loss is fixed.

## Keep the check in sync

Compare the working tree with the sync commit below. Look for new paths that can write the file, including untracked files.

```sh
git diff eb77a33a9d2a1e18d5a02c0b78b4a30dcd9597da -- go.mod go.sum 'internal/setup/*.go'
git status --short -- internal/setup
```

All paths below are under `internal/setup`.

| File | Code to compare |
|---|---|
| `file.go` | `read`, `editable`, `holds`, `swap`, `nameStrays`, and the calls that `instrument` watches |
| `install.go`, `uninstall.go` | `Install`, `installer.add`, `installer.plan`, `installer.apply`, `installer.save`, `Uninstall` |
| `edit.go`, `record.go` | `claudeFile`, `Config.plan`, `takeOut`, `clean`, `nameLeft`, `loadRecord`, `record.set` |
| `claude.go` | `currentHooks`, `addHooks`, `cutHooks` |
| `install_test.go` | `newMac`, `mac.launchctl`, `mac.age`, `older` |

If a call moves or splits, update the overlay and the control writes to match the code. Compare the operations even if the count holds. One new call can hide one missing call. Update each `minPositions` only after accounting for every changed position. Change the property only if [the promise](../../../docs/design.md#editing-a-persons-files) changes intentionally.

To test the check, use a scratch copy. Replace `unix.RENAME_EXCL` with `0` in `swap` and rerun the command. Look for a new loss in `install/initially_absent` just before `unix.RenamexNp`. At the sync commit, this change raised the loss count to 10. Drop the scratch change and confirm the original failures return.

Move the sync commit forward only after checking the code at that commit, the bounds, and the rerun. For changes that skipped this check, use `/maintain-formal-verification-skill`.
