# Caller checks

- Run shim tests from a private installation. The binary lives in `bin/himem`, with sibling tool symlinks. Build with `-ldflags "-X main.label=dev.himem.lab.$$"` to keep even a failed kickstart away from the installed job.
- Keep the queue descriptor open through exec. Closing any descriptor for that inode in the same process releases its fcntl locks. The daemon uses loss of the lock to recognise an unscheduled command.
- Do not set O_NONBLOCK on stderr, even on a dup. The parent shell and the real tool share the open file description. A pipe merged with stdout must get zero bytes of notices, while the same regular file still gets them.
- `taskpolicy` belongs to macOS, which strips `DYLD_*` from everything that it starts. `scheduled` puts them back with `/usr/bin/env` behind it. Test with a real `DYLD_` variable, because no error shows that one is gone.
- Go's runtime takes over most signals that the parent ignores. Only an ignored HUP or INT survives into the program, and the real tool must inherit both.
- argv[0] says nothing sure about which tool is meant, because a parent may set it. `main` goes by the name of the executed file.
- A tool installed as a script can name an interpreter that is missing. `execve` then reports that the script does not exist, so `missingInterpreter` looks for the cause.
- A caller rings at most four times. If the daemon dies after the fourth ring, the caller starts its command without scheduling. A test that kills the daemon more than three times must start new commands after every third kill.
- To make a write to stderr slow, run six loops of `dd` and `sync` on the same disk. Load on the processor alone does not do it. An exit drops a write that is still going on. An exec did not drop one in about 4,000 runs.
- Everything that the shim does after a signal happens while `admit` still runs. Test a change there with a full stderr, and let the daemon grant a turn or die during the wait.
