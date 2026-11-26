# What does one sample cost, by how much of the mount check it repeats?

- Date: 2026-11-26
- Kind: measurement on a real kernel
- Kernel: 6.17.0-35-generic on a development machine, x86-64; not one of the target kernels, 5.4 and 6.8
- cgroup: v2, mounted once, 31 lines in `mountinfo`
- Go: 1.26.8
- Tools: strace

## Question

The design can repeat its check of the mounts on every sample, or make it once when the levels are resolved.
How many system calls and how much processor time does each choice cost per sample?
Does a descriptor kept open on a cgroup file return a new value on a later `pread`?

## Method

`kerneltest/probe/samplecost/run.sh` builds the probe beside it and runs four ways of taking a sample.
Every sample reads `/proc/self/cgroup` and `/proc/meminfo` by path,
and `memory.max`, `memory.current` and `memory.stat` of each level, each file to its end.

| Way | What it does for the files of a level |
|---|---|
| reopen | opens each relative to a kept directory descriptor, reads, closes |
| reopen and check | the same, and reads the mount ID of each opened file from `/proc/self/fdinfo` |
| kept | `pread` from offset 0 on a descriptor kept open |
| resolve | reads `mountinfo`, walks from the mount point one component at a time and compares the mount ID of each directory, opens every file and reads its mount ID, reads `mountinfo` again |

The time is the processor time of the process, user and system, over 5000 samples.
The system calls are what `strace -c` counts for 1000 samples, less a run of no samples.
The probe makes its calls directly, so the Go runtime adds none of the kinds counted.

Two shapes were run:
the probe's own cgroup, a session scope three levels below the root, where three levels have memory files;
and, with `-path /user.slice -levels 1`, one level one directory below the mount point,
which is the closest this machine gets to a container that sees only its own level.

The last line of the run keeps `memory.current` of the deepest level open, reads it and writes 256 MiB.
It then reads the file again through the same descriptor and through a new one.

## Result

Three levels:

| Way | `openat` | `read` | `pread64` | `close` | Calls | Time |
|---|---|---|---|---|---|---|
| reopen | 11 | 22 | 0 | 11 | 44 | 21.4 µs |
| reopen and check | 20 | 40 | 0 | 20 | 80 | 33.9 µs |
| kept | 2 | 4 | 18 | 2 | 26 | 14.0 µs |
| resolve | 30 | 52 | 0 | 30 | 112 | 62.6 µs |

One level:

| Way | `openat` | `read` | `pread64` | `close` | Calls | Time |
|---|---|---|---|---|---|---|
| reopen | 5 | 10 | 0 | 5 | 20 | 9.6 µs |
| reopen and check | 8 | 16 | 0 | 8 | 32 | 13.8 µs |
| kept | 2 | 4 | 6 | 2 | 14 | 7.2 µs |
| resolve | 14 | 24 | 0 | 14 | 52 | 39.0 µs |

A first run of 2000 samples gave 27.9 µs for reopen on three levels, so the times vary by some tens of per cent between runs;
the counts of calls were the same in both.

The kept descriptor read 17539 MiB before and 17796 MiB after the 256 MiB were written, and a new descriptor read 17796 MiB.
A second run read 28942, 29200 and 29200 MiB.

## Conclusion

Per sample, averaged over ten samples:

| Rule | Three levels | One level |
|---|---|---|
| check every file on every sample, resolve on every tenth | 83 calls, 36.8 µs | 34 calls, 16.3 µs |
| check once, reopen the files | 44 calls, 21.4 µs | 20 calls, 9.6 µs |
| check once, keep the files open | 26 calls, 14.0 µs | 14 calls, 7.2 µs |

With a sample every 100 ms the most expensive rule uses 0.04% of one processor on three levels and 0.02% on one.
Checking once saves 7 µs to 23 µs per sample.
That is too small to decide between the rules: the case for checking once is that it needs fewer rules, not that it is cheaper.

On this kernel a kept descriptor of `memory.current` returns the current value on each `pread`.

## Limits

- The probe does the opens and reads of each rule, not a whole resolver.
  It parses `mountinfo` once at start and not in the timed loop, does not compare the second read with the first,
  reads the mount ID of a file in resolve without comparing it, and leaves `cgroup.controllers` out of the files of a level.
  The times are a low estimate of each rule, and no ceiling for a complete sampler.
- One machine and one kernel, which is not a target kernel.
  Plan 003 repeats the run on 5.4 and 6.8.
- `mountinfo` had 31 lines.
  The cost of resolve grows with that file, and a node that runs many containers has a far longer one; that was not measured.
- No cgroup had many descendants, so the cost of `memory.stat` on a large hierarchy was not measured.
- The `pread` check covered `memory.current` only, and other processes shared the level, so the rise is 257 and 258 MiB, not 256.
- No mount was placed over a file, so what a kept descriptor reads afterwards was not measured.
- cgroup v1 was not run.
