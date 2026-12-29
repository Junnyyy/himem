# Editing a person's files

- Change files outside `~/.himem` through `plan` and `swap`. `swap` stops when a file no longer holds what himem last saw, and install, rollback and uninstall all depend on that.
- `layout` and `made` say which names and types belong to himem. Add a new file of the daemon there, or uninstall leaves it. Write it as `<name>.himem-<digits>` and rename it, so that uninstall knows a leftover.
- When you change the text of a hook, the Codex block, the zsh line or the plist, the record already holds the older version. `TestAnOlderHimemIsReplacedAndRemoved` covers the upgrade.
- `launchctl print` exits with 113 for a label that launchd does not know, and with 112 when the login session does not exist. Only 113 means that the job is gone.
- `zsh -o sourcetrace` prints every startup file that zsh reads. `zsh -n` accepts a here-document that never ends, so parsing alone does not show that a last line runs.
- A forked child holds a copy of a `flock` until it execs. Unlock explicitly before you close the file.
- Doctor's cures are tested by following them. Give a new failure a case in `TestDoctorNamesTheProblemAndTheCure`.
