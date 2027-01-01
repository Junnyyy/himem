# Edit settings without losing user changes

Use `plan` and `apply` during install and `clean` during uninstall for files outside `~/.himem`. Write through `swap` so the edit stops if the file changes after planning.

## Records and recovery

- After an exchange or a move, the temporary name can hold the only copy of an editor's save. Check the displaced file before removing it. Run [setup-saves](../../.agents/skills/setup-saves/SKILL.md) for saves after `holds`. `TestAFileThatIsSavedDuringARunStays` saves before `apply`.
- `TestDoctorWordsAreComplete` checks every string in the setup package, including install and uninstall messages. Check `setupWords` in `tools/reports/words.go` before adding words to a message.
- A path may itself match `words.Denial`. Use `short` or `shownPath` to name a recovery file. In tests, check the whole displayed path. A temporary parent folder can make himem quote even a plain filename. With `RC_QUOTES` on, zsh reads adjacent single quotes inside a quoted word as an apostrophe. Test both settings.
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
