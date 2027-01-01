# Test the shim

Use a private installation with the binary at `bin/himem` and the tool links beside it. Build with `-ldflags "-X main.label=dev.himem.lab.$$"` so a test can't start the installed daemon.

## Waiting and cancellation

- Keep the queue descriptor open until `exec`. Closing any descriptor for that inode in the same process releases its `fcntl` locks. The daemon uses the lock to detect waiting callers.
- A caller tries at most four connections. In a crash test, submit fresh commands after every third daemon restart. After the fourth failure, the tool runs unscheduled.
- Never set `O_NONBLOCK` on stderr, even through a duplicate descriptor. The shell and the tool share its flags. Suppress notices for a merged pipe, but keep them for a shared regular file.
- To reproduce slow stderr writes, run six loops of `dd` and `sync` on the same disk. CPU load alone won't do it. Exiting can drop an unfinished write. A cancelled caller must exit without waiting for space or the daemon could start the command during that wait.
- Keep `TestAnInterruptedCallerStillRings` serial. It gives the four readers of the bell four Go workers and restores the old limit afterwards. With fewer workers the opens overlap less often. Check a change both with the retry in `ring` and with it removed.

## Starting the tool

- Test `scheduled` with a real `DYLD_` variable. macOS silently strips `DYLD_*` from `taskpolicy`. The shim restores them with `/usr/bin/env`.
- Check ignored `SIGHUP` and `SIGINT` across `exec`. Go resets most other ignored signals.
- A parent can set `argv[0]` to any string. Identify the tool by the executed file.
- A missing interpreter makes `execve` report that an existing script is missing. Cover both causes.
