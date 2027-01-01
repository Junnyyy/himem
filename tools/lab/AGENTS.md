# Change the lab

Update the [verification guide](../../.agents/skills/verify/SKILL.md) in the same commit as a lab command change.

## Keep runs separate

- Build each run's environment from scratch. Inheriting `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, or `ZDOTDIR` could send the installer to real settings files.
- Before starting the shell, wait until `launchd` is the parent. Otherwise the daemon can assign the run to the developer's own agent session.
- Give each feature a fresh lab. Earlier runs change the estimates. Stop the daemon before editing `history.json` because its in-memory copy can overwrite the file.
- A queued build during `$LAB check` can leave the first snapshot over 90 seconds old. Allow for [either idle message](../../.agents/skills/verify/features/status.md).
- Match command rows in tests. The status footer repeats `never ran`, and the idle dashboard names the last command to finish.
- Raise the estimate for `make hold` and the 30-day peak of its family. With that peak, a new target counts as unknown and waits. Without it, three small targets would let every new one skip the queue. Keep `hold` busy on at least a tenth of a core or the next command can start after 15 seconds.
- Set the terminal size with `stty` before starting `himem top`. On macOS, `script` creates a terminal without a size.

## Make teardown safe

- Assemble the lab in its evidence directory before moving it into place. Even an interrupted `up` must leave a working `down` command if the lab exists.
- Keep the shared lock until the agent process writes `process`. The exclusive lock in `down` then covers every run. Keep the group leader alive until its group exits so `down` can verify its PID and start time.
- Check for escaped processes before uninstalling. Once `down` writes `leaving`, reject new runs. Otherwise a shell could find the real `make` after uninstall.
- When unlocking files for removal, skip symbolic links and files with multiple hard links. Either can lead outside the lab.
