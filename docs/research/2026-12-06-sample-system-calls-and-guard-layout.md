# The system calls of a sample, and the layout of the guard

- Date: 2026-12-06
- Kind: measurement on a workstation, by benchmarks, profiles and `strace -c`
- Kernel: 6.17, cgroup v2, 32 processors, not idle; three levels with memory files and the real root visible
- Go: 1.26.8, linux/amd64
- Not measured: the target kernels 5.4 and 6.8, cgroup v1, a container with a CPU limit

## Question

One sample took 30 µs in a benchmark that takes them back to back, and 2.0 KiB in 46 allocations.
Where does the time go, what of it can the library save without changing which files a sample reads and when,
and does the layout of the `Guard` struct slow a query?

## Method

`BenchmarkSampleLive` takes samples back to back, "warm";
`BenchmarkSampleLiveCold` sleeps 100 ms before each, as the sampler does, "cold".
A profile of the processor and one of every allocation were taken of the warm benchmark,
and `strace -c` counted the system calls of 2000 samples.
The processor time of a process that runs one guard at 100 ms and nothing else was read from `getrusage` over 20 s, three times for each build.
Three ways to read the eleven files of a sample were timed apart from the library, warm and cold:
through `os.File`, by the bare descriptor opened anew, and by `pread` on descriptors that stay open.
`BenchmarkLevelBesideReservations` measures `Level` while other goroutines reserve and release without a pause;
the layouts were compared in runs that alternate the builds, 6 to 12 rounds.

## Results

### Where a sample spends its time

Warm, 73% of the processor time of a sample was inside system calls:
the reads of `memory.stat` 35%, the opens 22%, the closes 11%, `/proc/meminfo` 15%; parsing was about 8%.
One sample made 63 system calls: 22 `read`, 15 `fcntl`, 12 `openat`, 11 `close` and 3 `epoll_ctl`.
The `fcntl` and `epoll_ctl` calls and 22 of the 46 allocations came from `os.File`:
it asks whether a descriptor is non-blocking, offers a file of `/proc` to the poller, and sets a finalizer.

Cold, a sample took 195 µs, 6.5 times the warm one, and the reads of the cgroup levels were 158 µs of it.
`memory.stat` is what grows: its three reads took 12 µs warm and 110 µs cold (medians),
and the other eight files 12 µs and 45 µs.
The first `memory.stat` read after the pause pays most of it, whichever level it is:
read from the root down, the three took 100 µs, and from the process's own level up 98 µs.

### What was changed

| | Before | After |
|---|---|---|
| Warm sample | 30.2 µs | 26.8 µs |
| Cold sample | 196 µs | 169 µs |
| Allocated by a sample | 1984 B in 46 | 465 B in 17 |
| System calls of a sample | 63 | 45 |
| One guard at 100 ms, of one processor | 0.28% to 0.31% | 0.26% to 0.27% |

- A sample reads its files by the bare descriptor, opened anew as before and closed after one read to the end:
  no `fcntl`, no `epoll_ctl`, no `os.File`.
- The baseline of the cgroup levels is built when a resolution is installed, not after every sample.
- The channel that wakes the callers waiting for a sample is made when one waits, not at every sample.
- The two lines of `/proc/meminfo` are split without a slice.

Of the 17 allocations left, 12 are the names of the files, which `syscall.Openat` copies;
avoiding them needs `unsafe`, and was not done.

### The layout of the guard

With the level beside the available amount, `Level` took 0.25 ns alone and 4.6 ns beside 16 goroutines that reserve and release.
With 128 bytes between them it took 0.26 ns beside the same goroutines,
and a reservation with its release cost the same as before with 1, 4, 16 and 64 goroutines (7.3, 17.8, 26.3 and 40.8 ns).

Two wider separations were measured and not kept:

- The state and the budget moved away with the level:
  a reservation with its release took 20.4 ns with 4 goroutines where it took 17.7,
  and `Available` 0.37 ns where it took 0.25.
- The pending amount also on a line of its own: 41.7 ns with 16 goroutines where it took 26.5.

Putting the two flags of `sampled`, of `cgroup.Level` and the fifth flag of `Guard` together saves 8 bytes each,
of one object each;
`cgroup.Reading`, `waiter` and `config` cannot shrink.
None was changed.

### What was measured and left

- Descriptors of the files kept open and read with `pread`, which the design leaves as a limit (open question 5):
  the eleven reads took 12.1 µs warm where the bare descriptor opened anew took 24.6 µs, and 73 µs cold where it took 119 µs.
- A watchdog that wakes once a stale age and not once an interval:
  the process took 0.25% to 0.27% of one processor, which is not apart from the 0.26% to 0.27% of the build it was made from.

## Reading

Within the rule that a sample opens its files anew,
about a tenth of a sample's time was the library's to save, and it is saved.
What is left is the kernel's: three quarters of a warm sample,
and more of a cold one, where `memory.stat` makes the kernel add up its counters.
Only reading fewer files, or the same files less often, or through kept descriptors, lowers it further,
and each of those is a choice of the design.
The numbers are of one workstation; the two target kernels were not run.
