# Checking macOS readings

Run the live tests outside the command sandbox. It can deny process and pressure reads that the daemon uses. Check both `go test -race -count=1 ./internal/mac` and `CGO_ENABLED=0 go test -count=1 ./internal/mac` to exercise both link modes.

- Repeated short samples exposed cached `host_statistics` CPU counters. Use `host_processor_info` for the daemon's subsecond intervals and release each returned allocation with `mach_vm_deallocate`.
- In `kern.procargs2`, the path including its terminator occupies a multiple of eight bytes on Apple silicon. Trimming every NUL can move an environment variable into the displayable command when the first argument is empty.
- For tree timing run `CGO_ENABLED=0 go test -run '^$' -bench BenchmarkSnapshot ./internal/mac`. The benchmark includes the same-user process table and per-member usage reads. Its child processes exit when their pipes close.
- `vm.page_free_count` leaves speculative pages out. The free count in `host_statistics64`, which `vm_stat` starts from, includes them. Subtracting them from the sysctl counts them twice.
- `host_statistics64` gives ordinary programs 2 to 10 fresh answers per second and then a cached copy. The sysctl counters have no such limit.
