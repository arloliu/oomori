# The net that backs off, and a reclaim held only by its own calls

- Date: 2026-12-01 and 2026-12-02
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the builds in the table under Method

## Question

[Plan 009's report](2026-11-30-pressure-level-and-reclaim.md) left two findings to plan 011.
Short of room over heaps that are all live, each guard calls `debug.FreeOSMemory` for the net about every 30 s,
and the guards miss the aim for their cost.
A `Reclaim` is refused for 20 times as long as the guard's last call took, whoever asked for that call.

Does a net that waits longer while its calls cannot help bring the cost under the aims,
and what does it cost a cache dropped whole, the case the net exists for?
Does a `Reclaim` held back only by the calls that `Reclaim` asked for collect at its first call?
Are the runs that were never killed still never killed?

## Method

`kerneltest/guest/vm.sh oom` on each guest; each run is the probe in a new transient systemd scope with a memory limit.
The margin is 20% of the total and `GOMEMLIMIT` 90% of the limit unless a cell says otherwise.

### The builds

| Build | Tag | Commit | What it is |
|---|---|---|---|
| base | `exp/2026-12-01-net-base` | `79158e9` | The rule of plan 009, and the probe's cells for 600 s and for a reclaim after the net. |
| base, windows | `exp/2026-12-01-net-base-windows` | `de750f8` | The same library. Each window of processor time also gives the kernel time, the memory charged, the hits of the limit, and the guest's busy and steal time. The runs on 6.8 were built one commit before, `799f00b`, without the busy and steal time. |
| first | `exp/2026-12-01-net-backoff` | `691f3af` | The net's wait doubles after a call of its own that did not help, from 30 s to 2 minutes, and returns to 30 s after any call that helped. The jitter is drawn for each collection seen and adds up to half the wait. `Reclaim` is held for 20 times a call only by a call that a `Reclaim` waited for, and for one interval by any call. |
| second | `exp/2026-12-01-net-backoff-short` | `03d0c4a` | The first, but the net's wait doubles after every call of its own, helped or not, and returns to 30 s at a sample where the room is no longer short of the heap. |
| second, windows | — | `028fda0` | The second with the probe of "base, windows". |
| gate | `exp/2026-12-02-net-gate` | `8031558` | The second, windows, with doc comments changed. |

The second build exists because of what the first showed in the normal case:
calls that helped kept returning the net's wait to 30 s.
Those calls returned the garbage of the guard's own samples, see "What a sample allocates".

### The cells

- **Cost.** As in plan 009's report, the cells short of room, for 600 s instead of 120 s:
  the net's second call comes a minute after its first and the Go runtime's own forced collection after two,
  so 120 s shows neither.
  The stress test: 10 processes in 1 GiB under 30% of one processor, sampling every 500 ms, 800 MiB kept between them.
  The normal case: 3 processes in 1 GiB under one processor, sampling every 100 ms, 768 MiB kept.
  Every heap is all live and each process asks `CanAllocate` ten times a second for a size no budget holds.
  The control is the same processes without a guard, one run on each kernel at the base build.
  The processor time of the scope in each 10 s, the first 10 s left out.
  The guards' share is the mean with guards less the mean without, over the CPU limit.
  3 runs at the base, 2 at the first build and 4 at the second.
- **Reclaim after the net.**
  One process in 1 GiB, with one processor and with 30% of one, 5 runs a cell:
  128 MiB of bytes kept and every other small object of 192 MiB dropped;
  the same with 256 MiB dropped, which leaves the level critical before the drop;
  and 512 MiB of pointers held all live for 100 s, so that the net has called, with 192 MiB of buffers dropped beside it.
  The process calls `Reclaim`, and again after the time `Reclaim` says while it did not collect.
  At the base and the first build.
- **Dropped cache.**
  Plan 007's cell: one process in 1 GiB drops a cache that was live at the last collection and allocates nothing more;
  the time until `TryReserve` admits, or a waiting `Reserve` returns.
  With `GOGC` at 100 and off, and after the cache was held for 100 s over a heap all live. 3 runs.
  At the first and the second build; the base's figures are those of
  [plan 007's report](2026-11-29-calls-to-return-memory.md), whose chosen rule the base still has.
- **Shedding.** Plan 009's three processes that shed, on a refusal or by the level with `Reclaim`.
  5 runs at the first build on both kernels; 10 runs at the base and at the second build on 5.4.
- **Gate.**
  The 18 enforced cells of the burst, retained growth and free heap in pieces, 20 runs each, stopped at a first kill.
  At the gate build.

### Bursts of processor time from the host

In 9 runs of the first and second builds the scope's processor time rose to 3 to 13 times its usual for 20 to 80 s:
the same number of collections, the same number of the guard's calls, no hit of the memory limit.
The guests ran on a workstation of 32 threads that was not idle.

- 32 busy loops on the host for 40 s, during a cost run of the base build on 6.8, gave the same rise for those 40 s:
  windows of 561 to 1 650 ms against a median of 240 ms.
- The same during a run of the second build on 5.4:
  windows of 495 to 1 030 ms against 186 ms, and 1.7 to 2.5 s of steal time in each 10 s against at most 10 ms.
- One rise came by itself in a run of the second build on 6.8, with the host recorded every 10 s:
  7 windows of 652 to 1 608 ms, 2.4 to 5.8 s of steal time in each,
  while the host's load average rose from 3 to 30.

So a rise of this shape is what the host makes when it takes the guest's processors while a task of the scope holds them.
Of the 9 runs with a rise that came by itself, that one has the steal time and the host's load to show it;
the other 8 are attributed by their shape only.
All 9 were runs of the first or second build, and none fell in the base's runs with guards, about 150 minutes of them,
which ran at other hours.
A run with a rise is marked in the tables and left out of the ranges.

## Result

### What the guards cost, short of room

Share of the CPU limit, guards less control, over 590 s; each figure is one run.
The control took 3.8% and 3.3% of the limit in the stress test on 5.4 and 6.8, and 0.6% and 0.5% in the normal case.

| | Kernel | Base | First | Second |
|---|---|---|---|---|
| Stress test | 5.4 | 5.3%, 5.4%, 5.5% | 2.6%, 2.6% | 2.6%, 2.6% |
| Stress test | 6.8 | 4.9%, 5.1% | 2.1% | 1.9%, 2.1%, 2.1% |
| Normal case | 5.4 | 1.8%, 1.8%, 1.8% | 1.4%, 1.5% | 1.3%, 1.3%, 1.4% |
| Normal case | 6.8 | 1.6%, 1.6%, 1.6% | 1.1% | 1.0%, 1.0%, 1.0% |

Left out for a rise from the host: one run of the base on 6.8 (the loops, 7.1%),
two of the first on 6.8 (3.7% and 1.6%),
two of the second on 5.4 (6.3% and 1.7%), one more there under the loops (3.8%),
and two of the second on 6.8 (6.4% and 2.0%).

The costliest 10 s, in ms of processor time, runs with a rise left out:

| | Kernel | Limit | Control | Base | First | Second |
|---|---|---|---|---|---|---|
| Stress test | 5.4 | 3 000 | 475 | 547 to 562 | 403 to 452 | 439 to 488 |
| Stress test | 6.8 | 3 000 | 446 | 477 to 541 | 408 | 332 to 459 |
| Normal case | 5.4 | 10 000 | 377 | 496 to 527 | 497 to 500 | 371 to 491 |
| Normal case | 6.8 | 10 000 | 359 | 438 to 464 | 351 | 334 to 498 |

The control's costliest window is the Go runtime's forced collection, every 2 minutes, in all the processes at once:
15% to 16% of the limit in the stress test with no guard at all.

Calls to `debug.FreeOSMemory` by each guard in 600 s, and how many of them helped:

| | Kernel | Base | First | Second |
|---|---|---|---|---|
| Stress test | both | 18 to 20, none helped | 2 to 3, none helped | 2 to 3, none helped |
| Normal case | 5.4 | 19 to 20, none helped | 14 to 15, 6 to 7 helped | 13, 11 helped |
| Normal case | 6.8 | 19 to 20, none helped | 11 to 12, 4 to 5 helped | 9 to 10, 6 to 8 helped |

The scope was throttled for 5.4 to 17.5 s of the 600 s in the stress test at the base,
and for 2.1 to 3.9 s at the first and second builds,
against 3.4 to 3.7 s in the control.
The longest pause of a collector was 101 to 537 ms at the base and 101 to 470 ms at the other two in the stress test,
and at most 67 ms in the normal case at any build.

### What a sample allocates

One sample of three cgroup levels allocates 25.2 KiB in 98 allocations (`BenchmarkSampleLive`, on the host, 41 µs).
At an interval of 100 ms that is 252 KiB a second, a hundredth of 1 GiB in about 42 s,
and the guard calls when the room is short of the garbage it estimates.
In the normal case that explains the calls that remain, about one every 45 s to 60 s, most of which helped:
they return the guard's own garbage.
No counter tells the net's calls from the estimate's, so this is read from the timing and from the calls having helped.
At 500 ms the garbage reaches a hundredth of the total in about 3.5 minutes, past the runtime's forced collection,
and no such call was made.

### Reclaim after the net

5 cells, 5 runs each, 25 runs on each kernel.
No run was killed.

| | Base, 5.4 | Base, 6.8 | First, 5.4 | First, 6.8 |
|---|---|---|---|---|
| The first call collected | 1 of 25 | 4 of 25 | 25 of 25 | 25 of 25 |
| From the drop to the collection, small objects, one processor | 1.0 to 2.5 s | 0.03 to 2.7 s | 28 to 40 ms | 28 to 38 ms |
| The same, 30% of a processor | 2.9 to 9.8 s | 5.5 to 9.4 s | 0.10 to 0.30 s | 0.10 to 0.30 s |
| Beside 512 MiB of pointers after 100 s, one processor | 0.2 to 3.8 s | 0.2 to 3.2 s | 0.20 to 0.23 s | 0.22 s |
| The same, 30% of a processor | 6.8 to 15.4 s | 9.2 to 15.4 s | 0.69 to 0.80 s | 0.70 to 0.72 s |

Beside the pointers the call reported 191 to 193 MiB at the base and 192 to 201 MiB at the first build,
of 192 MiB dropped.
After every other small object dropped no room is reported at either build, as in plan 009's report.
The second build has the same code for `Reclaim` and was not run on these cells.

### The dropped cache

Seconds from the drop to the admission.
The first two rows hold the runs with `GOGC` at 100 and off together.
The first and second builds have 3 runs a cell; the base column is plan 007's, 2 runs a cell on each kernel.

| | Base, both kernels | First, 5.4 | First, 6.8 | Second, 5.4 | Second, 6.8 |
|---|---|---|---|---|---|
| `TryReserve` | 30.1 to 31.3 | 31.8 to 38.5 | 31.0 to 40.5 | 31.3 to 44.8 | 32.3 to 40.5 |
| `Reserve` | 0.16 to 0.18 | 0.17 to 0.18 | 0.17 to 0.18 | 0.17 | 0.17 to 0.18 |
| `TryReserve` after 100 s all live | 24.2 to 29.8 | 18.5, 20.7, 29.3 | 16.9, 18.4, 114.2 | 18.6, 27.5, 32.4 | 5.1, 11.8, 32.7 |
| `Reserve` after 100 s all live | 20.2 to 29.0 | 0.1, 0.2, 0.2 | 0.2, 0.2, 25.4 | 0.1, 0.2, 0.2 | 0.2, 0.2, 29.6 |

By the rule the net waits at most 2 minutes and half as much again after the last collection it saw, 3 minutes,
or the gap between two calls when that is longer.
With `GOGC` on, the runtime's forced collection comes within 2 minutes (read) and shows the dropped cache as free heap,
which the estimate then finds.
The cell after 100 s was run with `GOGC` at 100 only, so the 3 minutes are the rule's, not a measurement.
The 114 s fits a drop just after a collection with the net's wait at 2 minutes; that was not verified.

### Three processes that shed

No run was killed and no process that shed by the level was refused, at any build.

| | Kernel | Runs | Processor time, on a refusal | By the level with `Reclaim` | `Reclaim` calls of the largest process |
|---|---|---|---|---|---|
| Base | 5.4 | 10 | 6.1 to 6.8 s | 7.1 to 7.3 s | 59 to 338 |
| First | 5.4 | 5 | 5.6 to 6.6 s | 7.2 to 7.3 s | 61 to 365 |
| Second | 5.4 | 10 | 5.6 to 6.8 s | 6.8 to 7.7 s | 56 to 139 |
| Plan 009 | 6.8 | 5 | 5.5 to 5.7 s | 6.1 to 6.2 s | 59 to 71 |
| First | 6.8 | 5 | 5.2 to 5.7 s | 6.1 to 6.2 s | 60 to 63 |

Left out for a rise from the host: one run of the first build on 5.4 (18.8 s) and two of the second (19.7 and 16.6 s).

### Kills

At the gate build no enforced run was killed: 18 cells, 20 runs each, 360 runs on each kernel.
The 11 cells with no guard, run once each, were killed in 7 on each kernel, as in plan 007's gate,
and the one whose guard only watches was not.
The cells that reach the changed rules were not killed either, at the first and second builds:
72 runs of the dropped cache, 50 of the reclaim, 24 of the cost and 40 of the shedding.

## Conclusion

- The net that backs off halves the guards' cost in the stress test, from 4.9% to 5.5% of the CPU limit to 1.9% to 2.6%,
  and each guard makes 2 to 3 calls in 600 s where it made 18 to 20.
  In the normal case the cost falls from 1.6% to 1.8% to 1.0% to 1.4%.
- No build, and no guard at all, keeps every 10 s under the aims:
  the runtime's forced collection alone takes 15% to 16% of the limit in one window of the stress test.
  At the second build the costliest window is within 13 ms of the control's in the stress test
  and 114 to 139 ms above it in the normal case, 1.1 to 1.4 points.
- The first and second builds do not differ in cost by more than runs of one build do.
  The second ties the wait to the room, not to whether a call returned the guard's own garbage.
- A cache dropped whole, in a program that only asks, is found 31 to 45 s later where it was found 30 to 32 s later,
  and after a long time all live in 5 to 33 s, once in 114 s; the rule allows 2 minutes, and 3 with `GOGC` off.
  A waiting `Reserve` finds it in 0.2 s, twice in 12 runs after a time all live in 25 to 30 s, where it took 20 to 29 s.
- A `Reclaim` held only by the calls `Reclaim` asked for collected at its first call in every run,
  50 of 50 against 5 of 50,
  and in under a second where the caller had waited up to 15 s.
- Shedding costs the same processor time at every build.

## Limits

- One control run on each kernel; the shares rest on it, the differences between builds do not.
- The processes of a cost cell start together; processes started apart were not run.
- A net with a longer fixed period was not built, nor a doubling to less than 2 minutes.
- The cells for a reclaim were run at the first build only, and the shedding at the second on 5.4 only.
- The dropped cache at the base is plan 007's measurement, 2 runs, not a run of this plan.
- Eight of the nine rises that came by themselves have no steal time or host record,
  and all nine fell in runs of the first and second builds.
- The sampler's allocations were measured on the host, by a benchmark, with three levels.
- The gate's cells last 5 s or make one request, and call no `Reclaim` (read in the probe),
  so they reach neither the net nor the gap before a reclaim.
  They show that the rules they do reach were not broken;
  the cells that reach the changed rules are the cost, the reclaim, the dropped cache and the shedding,
  186 runs at the first and second builds without a kill.
