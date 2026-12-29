# Caller checks

- Run shim tests from a private installation. The binary lives in `bin/himem`, with sibling tool symlinks. Build with `-ldflags "-X main.label=dev.himem.lab.$$"` to keep even a failed kickstart away from the installed job.
- Keep the queue descriptor open through exec. Closing any descriptor for that inode in the same process releases its fcntl locks. The daemon uses loss of the lock to recognise an unscheduled command.
- Do not set O_NONBLOCK on stderr, even on a dup. The parent shell and the real tool share the open file description. A pipe merged with stdout must get zero bytes of notices, while the same regular file still gets them.
