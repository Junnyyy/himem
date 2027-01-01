# Check macOS readings

Run both link modes outside the command sandbox. The sandbox can block process and memory pressure reads.

```sh
go test -race -count=1 ./internal/mac
CGO_ENABLED=0 go test -count=1 ./internal/mac
```

- For subsecond CPU samples, use `host_processor_info` and release the returned array with `mach_vm_deallocate`. `host_statistics` can repeat cached counters.
- `vm.page_free_count` excludes speculative pages. The counter behind `vm_stat` includes them. `host_statistics64` caches results after 2 to 10 fresh reads per second.
- `proc_pid_rusage` flavor 6 has `ri_page_wait_time_mach` in the macOS 27 SDK. The public macOS 26 source has reserved space there. On macOS 27.2 it covered 88% of the run time of a process that read random pages of a mapped file, and at most 0.07% for about 720 processes that looked idle. Nobody has confirmed that it covers swap. The page fault count can't replace it, because 4 or 5 of those idle processes had 64 or more faults per second.
- On Apple silicon, `kern.procargs2` pads the executable path and terminator to a multiple of eight bytes. Skipping every NUL can expose an environment variable as an argument when the first argument is empty.

To time a process tree snapshot, run `CGO_ENABLED=0 go test -run '^$' -bench BenchmarkSnapshot ./internal/mac`. The benchmark includes the same user's process table and each member's usage.
