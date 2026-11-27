# What does the guard's sampler cost five levels deep, and how often does a sample fail?

- Date: 2026-11-27
- Kind: measurement on one development machine
- Machine: Linux 6.17, 32 hardware threads, cgroup v2 with 31 lines of `mountinfo`, Go 1.26.8
- Probes: `kerneltest/probe/samplecost` and `kerneltest/probe/guard`, each run in a transient user scope with a memory limit,
  which puts the process five cgroup levels deep, every level with the memory controller

Superseded in part: where an idle guard's processor time goes is measured in [2026-11-27-sampling-interval-cost.md](2026-11-27-sampling-interval-cost.md).

## Question

The earlier runs read 1 to 4 levels ([development machine](2026-11-26-sample-cost-by-check-level.md),
[target kernels](2026-11-26-sample-cost-target-kernels.md)).
What does a sample cost at five levels, by each way of reading, and what does the guard's own sampler cost?
The starting gates of plan 003 ask for less than 1% of one core and less than 1 ms a sample.
How often does a sample fail on a working system over an hour of load, at 100 ms and at 250 ms?
That gate asks for less than 0.1% of samples.

## Method

- `samplecost`, by its `run.sh`, 5000 samples for each way, the files of the design's list for cgroup v2.
- `BenchmarkSampleLive`: the guard's `sample()` through the real readers of the machine, in a loop, without the sampler goroutine.
- `guard -mode idle`: a guard alone in the process for 30 s; the processor time of the process, user and system,
  divided by the samples, at 100 ms and 250 ms, and at `GOMAXPROCS` 1 and 4 for 20 s at 100 ms.
- `guard -mode degraded`: one process at 100 ms and one at 250 ms, side by side for one hour.
  Each held 8 goroutines that reserve 1 to 8 MiB with `TryReserve`, fill it, release it and keep it up to 50 ms,
  and 8 goroutines that only keep a processor busy, so 16 of the 32 threads were busy.
  It polls `Stats` ten times an interval and counts a success when the time of the last success moves
  and a failure when the count of failures in a row rises.
  A failed sample leaves the guard degraded for a whole interval, so no failure falls between two polls.

## Result

`samplecost`, five levels:

| Way | Calls | Time |
|---|---|---|
| reopen | 88 | 42.7 µs |
| reopen and check | 168 | 66.7 µs |
| kept | 48 | 22.3 µs |
| resolve | 219 | 122.3 µs |

The counts of the probe equalled those of `strace -c`.
A kept descriptor of `memory.current` and of `memory.stat` read the 256 MiB the probe had just written,
as a new descriptor did.

`BenchmarkSampleLive`, five levels: 54.1 µs, 37080 bytes and 145 allocations a sample.
At three levels, outside the scope: 47.1 µs, 25784 bytes and 98 allocations.
In the profile, 64% of the time is in system calls.

`guard -mode idle`:

| Interval | `GOMAXPROCS` | Processor time per sample | Share of one core |
|---|---|---|---|
| 100 ms | 32 | 338 µs | 0.34% |
| 250 ms | 32 | 242 µs | 0.10% |
| 100 ms | 1 | 310 µs | 0.31% |
| 100 ms | 4 | 261 µs | 0.26% |

`guard -mode degraded`, one hour:

| Interval | Samples that succeeded | Samples that failed | Polls in the degraded or stale state | Widest gap between two successes |
|---|---|---|---|---|
| 100 ms | 35999 | 0 | 0 | 103 ms |
| 250 ms | 14399 | 0 | 0 | 253 ms |

## Conclusion

The gates are met on this machine.
The process, holding only the guard, took 0.34% of one core at 100 ms and 0.10% at 250 ms,
an upper bound on the sampler's share.
A sample took 54 µs in a loop; the process spent 242 to 338 µs of processor time per sample when idle,
which is still below 1 ms.
The difference is not the sample's own work,
and it does not shrink with `GOMAXPROCS`;
it is probably the runtime's own work at each wake-up and cold caches after 100 ms of sleep,
which was not measured apart.
No sample failed in an hour at either interval, under load on half the machine.

At five levels a kept descriptor costs about half a reopen, as at fewer levels.

## Limits

- One machine and one kernel, 6.17; the target kernels were measured at 1 to 4 levels only.
- The counter of failures never saw one, so its ability to count one is not tested on a real kernel;
  a failure needs a cgroup file taken away, which needs a mount made by root.
- The load was this probe's own; it put no pressure on memory near the limit, and the kernel reclaimed nothing.
- A failure that does not reach `Stats`, such as one hidden by a sample that never finished, would show as a gap between successes;
  the widest gap was one interval and 3 ms.
