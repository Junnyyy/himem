# Edit settings without losing user changes

Use `plan` and `apply` during install and `clean` during uninstall for files outside `~/.himem`. Write through `swap` so the edit stops if the file changes after planning.

## Records and recovery

- Remove the old entry, save the record, then write the replacement. `TestAStopInsideOneEdit` and `TestARunThatStopsCanBeContinuedOrRemoved` cover interruptions.
- Store file contents as bytes. `encoding/json` replaces invalid UTF-8 in strings and would corrupt a Latin-1 file.
- Only `cut` can remove a recorded entry from a file the user changed. Use `has` to report a possible entry or decline an edit. A filename alone never proves ownership outside `~/.himem`.
- A `leave` from `takeOut` means the entry or surrounding text changed. Tell the user what remains. A `leave` from `swap` means the file is inaccessible. Fail `clean` and keep the record for a retry. `TestObstacles` covers both cases.
- Check changed entries with `TestAnOlderHimemIsReplacedAndRemoved`. If the record format changes, increment `recordVersion` and keep reading the old format.
- Add new locations for entries to `everywhere`. Register new daemon files in `laterFiles` in [layout.go](layout.go). Name temporary files `<name>.himem-<digits>`. If you remove a tool from `Config.Tools`, account for existing shims.
- Add a case to `TestDoctorNamesTheProblemAndTheCure` for each new failure. The test follows the suggested fix.

## macOS and shell behavior

- `launchctl print` exits with 113 for an unknown label and 112 for a missing login session. Only 113 confirms removal.
- Release `flock` explicitly. A forked child retains the descriptor until `exec`. After a killed install, a retry can briefly see a live lock.
- For directory edits, request the specific right in `sys/unistd.h`. `W_OK` also checks for unrelated rights such as creating directories.
- `zsh -o sourcetrace` lists startup files. `zsh -n` accepts an unfinished `&&`, loop, or here-document at EOF. Use `functions[f]=$text` to parse without executing the text and inspect `$functions[f]`.
- Strip carriage returns before `jsontext.WithIndent`. It accepts only spaces and tabs.
- `defaults write` can convert an XML plist to binary. Searching only for XML can miss an entry.
