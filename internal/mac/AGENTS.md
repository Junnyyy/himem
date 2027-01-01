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
- `Reading.CompressorShare` comes from two cheap counters, as `1 - level/100 * total pages / (total pages - vm.page_wired_count)`, where `level` is `kern.memorystatus_level`. On a 48 GB Mac it read zero to two percentage points above `vm_stat`, because macOS rounds the level down and some unwired pages belong to neither side. Nobody has compared them during a warning.
- `vm.compressor.swapper.swapins_total` includes reads that reclaim swap files. Decompressions include normal use of idle apps. Neither count shows thrashing by itself.
- On Apple silicon, `kern.procargs2` pads the executable path and terminator to a multiple of eight bytes. Skipping every NUL can expose an environment variable as an argument when the first argument is empty.

- `responsibility_get_pid_responsible_for_pid` is private, so `apps.go` looks it up with `dlsym`. Don't add a `cgo_import_dynamic` line for a private symbol: if macOS drops it, the binary no longer starts. Check after a macOS release that `TestResponsibleProcessIsFound` passes.
- To time one reading of the apps, run `CGO_ENABLED=0 go test -run '^$' -bench BenchmarkReadApps ./internal/mac`.

To time a process tree snapshot, run `CGO_ENABLED=0 go test -run '^$' -bench BenchmarkSnapshot ./internal/mac`. The benchmark includes the same user's process table and each member's usage.
