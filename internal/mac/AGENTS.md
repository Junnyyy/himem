# Check macOS readings

Run both link modes outside the command sandbox. The sandbox can block process and memory pressure reads.

```sh
go test -race -count=1 ./internal/mac
CGO_ENABLED=0 go test -count=1 ./internal/mac
```

- For subsecond CPU samples, use `host_processor_info` and release the returned array with `mach_vm_deallocate`. `host_statistics` can repeat cached counters.
- `vm.page_free_count` excludes speculative pages. The counter behind `vm_stat` includes them. `host_statistics64` caches results after 2 to 10 fresh reads per second.
- `proc_pid_rusage` flavor 6 has `ri_page_wait_time_mach` in the macOS 27 SDK. The public macOS 26 source has reserved space there. On macOS 27.2 it covered 88% of the run time of a process that read random pages of a mapped file, and at most 0.07% for about 720 processes that looked idle. Nobody has confirmed that it covers swap. The page fault count can't replace it, because 4 or 5 of those idle processes had 64 or more faults per second.
- When `vm.page_pageable_external_count` is below `vm.vm_page_filecache_min`, macOS prefers to compress inactive memory rather than drop cached files. Fast allocation can lift that protection. A test that fills memory must watch the compressor as well as `Reading.Free`.
- `Reading.CompressorShare` comes from `host_statistics64`, the call that `vm_stat` uses. An earlier version used `kern.memorystatus_level` and `vm.page_wired_count`. It worked on macOS 27.2 but read nothing on macOS 26 in CI. Nobody has compared the share with `vm_stat` during a warning.
- `vm.compressor.swapper.swapins_total` includes reads that reclaim swap files. Decompressions include normal use of idle apps. Neither count shows thrashing by itself.
- On Apple silicon, `kern.procargs2` pads the executable path and terminator to a multiple of eight bytes. Skipping every NUL can expose an environment variable as an argument when the first argument is empty.
- In [XNU 12377.121.6](https://github.com/apple-oss-distributions/xnu/blob/xnu-12377.121.6/bsd/kern/kern_proc.c#L4272), `kern.proc.*` uses `proc_iterate`. It takes a process reference through `proc_find` and keeps it while `proc_transwait` waits for `P_LINTRANSIT` to clear. A FIFO open in a `posix_spawn` file action can hold up that query indefinitely. A query for one PID waits only if that process is the one being launched. A query for a user or for all processes waits for any. `kern.procargs2` is a separate query.
- [`proc_listpids`](https://github.com/apple-oss-distributions/xnu/blob/xnu-12377.121.6/bsd/kern/proc_info.c#L361) scans under the process list lock. It returns bytes, and a full buffer can mean a partial list. `proc_pidinfo` and `proc_pid_rusage` skip `proc_transwait`, but `proc_find` can still sleep in `proc_ref_wait_for_exec` during `P_REF_IN_EXEC` and sometimes `P_REF_WILL_EXEC`. Keep per-PID reads of unrelated processes out of daemon samples.

- `kern.boottime` moves with the clock when someone sets it. Compare it with a saved time only to tell whether the Mac restarted in between, and accept a wrong answer after a large change of the clock.
- `responsibility_get_pid_responsible_for_pid` is private, so `apps.go` looks it up with `dlsym`. Don't add a `cgo_import_dynamic` line for a private symbol. If macOS drops the symbol, the binary no longer starts. After a macOS release, check that `TestResponsibleProcessIsFound` passes.
- To time one reading of the apps, run `CGO_ENABLED=0 go test -run '^$' -bench BenchmarkReadApps ./internal/mac`.

To time a process tree snapshot, run `CGO_ENABLED=0 go test -run '^$' -bench BenchmarkSnapshot ./internal/mac`. Check all three sizes because each call to list a process's children scans the process list.
