# Editing a person's files

- Change files outside `~/.himem` only through `plan` and `apply` in install and `clean` in uninstall. They end in `swap`, which stops when a file no longer holds what himem last saw.
- `apply` takes the old entry out, saves the record, and writes the new entry, in that order. A file then never holds an entry that the record does not know. `TestAStopInsideOneEdit` and `TestARunThatStopsCanBeContinuedOrRemoved` cover each stop.
- Only `cut` may choose what to delete from a file that a person changed, and it goes by the record. `has` goes by sight. Use it to name an entry or to decline an edit, never to delete.
- The record keeps texts as bytes. `encoding/json` replaces bytes in a string that are not UTF-8, so a string would not give a Latin-1 dotfile back.
- When you change the text of a hook, the Codex block, the zsh line or the plist, the record already holds the older one. `TestAnOlderHimemIsReplacedAndRemoved` covers the upgrade. When you change the shape of the record, raise `recordVersion` and read the older shape, or every installation counts as damaged.
- `layout.go` says which names and types belong to himem. Add a new file of the daemon to `laterFiles`, or uninstall leaves it. Write it as `<name>.himem-<digits>` and rename it, so that uninstall knows a leftover.
- Shims go by the names in `Config.Tools`. If you drop a tool from that list, its shim stays in `bin` until something removes it.
- `launchctl print` exits with 113 for a label that launchd does not know, and with 112 when the login session does not exist. Only 113 means that the job is gone.
- `zsh -o sourcetrace` prints every startup file that zsh reads.
- `zsh -n` accepts `a &&`, `for x in a b` and an open here-document at the end of a file, so it does not show that a line below stands alone. `functions[f]=$text` parses without running, and `$functions[f]` prints how zsh read it.
- `jsontext.WithIndent` panics on anything but spaces and tabs. Take `\r` out of an indentation first.
- A forked child holds a copy of a `flock` until it execs. Unlock explicitly before you close the file.
- Doctor's cures are tested by following them. Give a new failure a case in `TestDoctorNamesTheProblemAndTheCure`.
- Add a file that can hold an entry to `everywhere`. Both the search for entries at the end of uninstall and the search for leftovers go by it.
- `defaults write` turns a plist into a binary one, so an entry in it cannot be found as XML.
- A child that a killed installer was about to start keeps the lock until it execs, for up to 0.4 s in a loaded test. The next run is refused once. That is not a stale lock.
- `File.Sync` is most of the test time, because macOS flushes the disk one caller at a time. Parallel tests help less than you would expect.
