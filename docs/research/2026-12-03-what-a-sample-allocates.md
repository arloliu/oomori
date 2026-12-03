# What a sample allocates

- Date: 2026-12-02 and 2026-12-03
- Kind: measurement on a workstation (the benchmark) and on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the builds in the table under Method

## Question

[Plan 011](../plans/011-net-calls-and-reclaim-gap.md) measured what one sample of the guard allocates,
25 KiB in 98 allocations.
It read from the timing of the calls that, in the normal case of the design envelope,
a guard short of room called `debug.FreeOSMemory` 9 to 13 times in 600 s to return that garbage
([report](2026-12-01-net-backoff-and-reclaim-gap.md)).
[Plan 013](../plans/013-large-requests-from-several-processes.md) then found two processes that were refused every request
and paused until a guard's own call returned their buffers, and could not say what brought that call
([report](2026-12-03-large-requests-from-several-processes.md)).

Where do the allocations of a sample come from, and how few can they be?
With fewer, do the calls of the normal case go, and what do the guards cost then?
Was it the garbage of the samples that ended a pause, and that found a cache dropped whole?

## Method

### The builds

| Build | Tag | Commit | What it is |
|---|---|---|---|
| second of plan 011 | `exp/2026-12-01-net-backoff-short` | `03d0c4a` | The rule the library has, measured for plan 011. The cost cells and the dropped cache are compared with its runs. |
| before | `exp/2026-12-03-large-requests-pause` | `1d7393d` | The library as plan 013 left it: the same rule and the same sampler, and the probe's cells of the pair. |
| after | `exp/2026-12-03-sample-buffers` | `d733b5b` | The same, but a sample reads each file into a buffer that is used again and parses the bytes. |

Between "before" and "after" only the reading and parsing of the files of a sample differ;
the probe and the cells are the same.

### The benchmark and the profile

`BenchmarkSampleLive` takes samples of the machine it runs on through the real readers, without the sampler's goroutine:
a workstation with Linux 6.17 and cgroup v2,
with three cgroup levels, `/proc/meminfo` and the runtime's metrics in each sample.
The profile is that benchmark with `-memprofile` at a rate of 1, read by bytes allocated.

### The cells

Each run is the probe in a new transient systemd scope with a memory limit, by `kerneltest/guest/vm.sh oom`.

- **Cost.**
  The cells of plan 011 short of room, for 600 s, with guards only (`costguards`), 2 runs on each kernel.
  The stress test: 10 processes in 1 GiB under 30% of one processor, sampling every 500 ms.
  The normal case: 3 processes in 1 GiB under one processor, sampling every 100 ms.
  Every heap is all live and each process asks `CanAllocate` ten times a second for a size no budget holds.
  The control is plan 011's, the same processes without a guard, one run on each kernel on 2026-12-01;
  it was not run again, so the builds were not measured one after the other.
  The host's load and its pressure on the processors were recorded every 10 s beside the runs.
- **The pair that pauses** (`pairpause`).
  Plan 013's cell: two processes in 256 MiB, 4 goroutines in each asking for 16 to 32 MiB at once for 180 s,
  asking alone and reserving, without `Reclaim`; the margin is 51 MiB.
  5 runs a cell on each kernel, against the 5 of the build before.
- **The pair for 5 s** (`reclaimpair`).
  The same two processes for 5 s, with and without `Reclaim`, 20 runs a cell, against the 20 of the build before.
  Added after the first reading of the cell above; see "Kills at the start".
- **The dropped cache** (`drop`).
  Plan 007's cell, as plan 011 ran it: one process drops a cache that was live at the last collection
  and allocates nothing more; the time until `TryReserve` admits, or a waiting `Reserve` returns.
  In 256 MiB with `GOGC` at 100 and off, and in 1 GiB after the cache was held for 100 s over a heap all live.
  3 runs a cell, against the 3 of plan 011's second build.
  Added after the first reading as well.

How the two added cells would be read was written into the plan before they were read.

## Result

### Where the allocations came from

One sample of three levels allocated 25 786 bytes in 98 allocations.
By bytes: 65% in `io.ReadAll`, which starts each file at 512 bytes and grows;
18% in the conversion of what was read to a string;
7% in the parsing of `/proc/meminfo`; 4% in opening the files.

With one buffer taken from a pool for each read and given back after the parse,
and the parsers working on the bytes, one sample allocates 1 968 bytes in 45 allocations.
Of what is left, about 1.1 KiB is the `os.File` of the 11 files opened in a sample
and 0.2 KiB their paths as the system call takes them;
the rest is under 200 bytes each: the slice of readings, the published state, the wake of the waiters.
The files are still opened by `os.OpenFile`; reading by the descriptor alone was not tried.

A sample took 29.6 to 30.4 µs where it took 35.3 to 35.8 µs, 5 runs of each build, one build after the other.

At an interval of 100 ms that is 19 KiB a second where it was 252 KiB.
The Go runtime collects by itself every 2 minutes (read: `forcegcperiod`),
so between two collections the samples leave at most 2.3 MiB:
a hundredth of the total only where the total is under about 230 MiB.
That is arithmetic from the workstation's sample, not a measurement.

### What the guards cost, short of room

Calls to `debug.FreeOSMemory` by each guard in 600 s, and how many of them helped:

| | Kernel | Second of plan 011 | After |
|---|---|---|---|
| Stress test | both | 2 to 3, none helped | 2 to 3, none helped |
| Normal case | 5.4 | 13, 11 helped | 3, none helped |
| Normal case | 6.8 | 9 to 10, 6 to 8 helped | 2 to 3, none helped |

The calls that helped are gone, and the normal case now makes as many calls as the stress test.
No counter tells the net's calls from the estimate's;
that those left are the net's is read from that count and from none of them having helped.
So the reading of plan 011 holds: the calls that are gone returned the garbage of the guard's own samples.
In the normal case a process made 10 to 13 collections in 600 s where it made 15 to 19,
and its collector took 1.0 to 1.4 s of processor time where it took 1.4 to 2.2 s.

Share of the CPU limit, guards less control, over 590 s; each figure is one run:

| | Kernel | Second of plan 011 | After |
|---|---|---|---|
| Stress test | 5.4 | 2.6%, 2.6% | 2.3%, 2.4% |
| Stress test | 6.8 | 1.9%, 2.1%, 2.1% | 2.0%, 2.2% |
| Normal case | 5.4 | 1.3%, 1.3%, 1.4% | 0.9%, 0.9% |
| Normal case | 6.8 | 1.0%, 1.0%, 1.0% | 0.7%, 0.8% |

The normal case is 0.2 to 0.5 points lower in all 4 runs, which is the size of the collector time saved:
about 0.5 s a process, 1.5 s of the 600 s of one processor, 0.25 points.
The runs compared are two days apart and share one control, so no more is read from the difference than its direction.
No run had a rise from the host: the steal time was at most 40 ms in a window,
and the host's load average at most 3.1.

The costliest 10 s was 355 and 392 ms in the stress test on 5.4, 329 and 332 ms on 6.8,
and 347 to 492 ms in the normal case, within the ranges of plan 011.
The scope was throttled for 2.6 to 3.3 s of the 600 s in the stress test and not at all in the normal case.

### What ends a pause

| First pause of a run | Before | After |
|---|---|---|
| 5.4 | 12.3 to 12.8 s (7) | 31.2 to 40.9 s (4) |
| 6.8 | 17.8 to 20.5 s (8) | 30.2 to 41.2 s (6) |

The first pause starts with the run, when the first requests have filled the cgroup; the count of pauses is in brackets.
With the sampler that allocates less it lasts as long as the net waits:
30 s after the last collection, and up to half as much again by the share each guard draws.
Only the sampler differs between the two builds,
so what plan 013 could not isolate is settled: the garbage of the samples brought the call that ended a pause.
At 252 KiB a second it reaches a hundredth of 256 MiB in about 10 s by the workstation's figure.

Of the 11 later pauses of the build after, 9 were 31.9 to 37.3 s long.
The other two, 6.4 and 14.6 s, began at the end of the pause before them,
too soon after its collections for the net, and no `Reserve` waits in this cell:
the estimate of the garbage brought those calls, by what the process allocated when the pause before ended.

As before, no guard called and no collection was forced during a pause,
and a guard of at least one process had called around the end of 17 of the 21 pauses;
the other 4 were followed by a kill within 0.1 s, before the next line of either process.
What follows a pause is unchanged:
within 200 ms of its end 4 to 10 requests, 100 to 216 MiB, were admitted, and the kill came 0.0 to 2.9 s after it.

| Killed, of 5 runs of 180 s | Before, 5.4 | After, 5.4 | Before, 6.8 | After, 6.8 |
|---|---|---|---|---|
| Asking alone | 5 | 5 | 5 | 5 |
| Reserving | 5 | 5 | 4 | 4 |

### Kills at the start

In the cell above 9 of the 20 runs of the build after were killed within 2 s of their start,
against 8 of the 40 runs of 180 s of the build before (the 20 of this cell and the 20 of plan 013's `pairlong`).
A kill at the start comes before either process has written what it was admitted.
So the cell of 5 s was run, 20 times a cell:

| Killed, of 20 runs of 5 s | Before, 5.4 | After, 5.4 | Before, 6.8 | After, 6.8 |
|---|---|---|---|---|
| Asking alone | 6 | 6 | 4 | 7 |
| Reserving | 3 | 0 | 2 | 1 |
| Asking alone, with `Reclaim` | 20 | 20 | 20 | 20 |
| Reserving, with `Reclaim` | 5 | 10 | 10 | 8 |

Without `Reclaim`: 6 of 40 after against 9 of 40 before on 5.4, and 8 against 6 on 6.8.
The rule written before the runs read up to 18 and 14 as no different, so the 9 of 20 are read as chance.
The rule did not cover the cells with `Reclaim`.
Reserving with it on 5.4, 10 of 20 were killed where 5 were;
plan 013 had 5 to 11 of 20 in that cell over its builds and kernels.

### Samples that failed

None.
In the runs of the build after, on both kernels, no line of a process reports a stale answer
or a state other than healthy, in the cost cells, the pair and the dropped cache.

### The dropped cache

Seconds from the drop to the admission.
The rows in 256 MiB hold the runs with `GOGC` at 100 and off together, 6 runs; the rows in 1 GiB have 3.

| | Second of plan 011, 5.4 | After, 5.4 | Second of plan 011, 6.8 | After, 6.8 |
|---|---|---|---|---|
| `TryReserve`, 256 MiB | 31.2 to 44.8 | 30.0 to 42.0 | 32.3 to 40.5 | 30.4 to 41.9 |
| `Reserve`, 256 MiB | 0.2 | 0.2 | 0.2 | 0.2 |
| `TryReserve`, 1 GiB after 100 s all live | 18.6, 27.5, 32.4 | 7.3, 14.9, 15.5 | 5.1, 11.8, 32.7 | 6.0, 17.0, 115.2 |
| `Reserve`, 1 GiB after 100 s all live | 0.1, 0.2, 0.2 | 0.2, 0.2, 0.2 | 0.2, 0.2, 29.6 | 0.2, 0.2, 26.5 |

Nothing changed.
In 256 MiB the cache was admitted after the net's wait, as predicted.
In 1 GiB it was predicted later than before, over 33 s in most runs, and it was not:
6.0 to 17.0 s in 5 of the 6 runs and 115.2 s in one,
where plan 011 had 5.1 to 32.7 s at its second build and 114.2 s once at its first.

The prediction took the calls that found the cache there for calls that returned the garbage of the samples.
They were the net's.
While the cache was held the guard called once in a run, at both builds,
and twice in the run of 115.2 s and in the two runs where `Reserve` waited 26.5 and 29.6 s.
The guard calls for its estimate of the garbage only when the available amount is under that estimate,
and here about 330 MiB was available by the sizes of the cell, 1 GiB less the margin of 5% and the 640 MiB kept;
that figure is computed, not read from a run.
In the run of 115.2 s the second call came before the drop and found the cache live,
which leaves the net's wait at 2 minutes;
which collection found the cache then was not recorded.

## Conclusion

- One sample of three levels allocates 2.0 KiB in 45 allocations where it allocated 25 KiB in 98,
  and takes 30 µs where it took 35 µs, on the workstation.
- The calls that returned the garbage of the samples are gone.
  In the normal case a guard short of room makes 2 to 3 calls in 600 s where it made 9 to 13,
  the same as in the stress test, and its process spends about 0.5 s less in the collector.
  The guards took 0.7% to 0.9% of the limit there, 0.2 to 0.5 points less than at plan 011;
  the runs are two days apart, so only the direction is read.
- Those calls came only where the available amount was under the estimate of the garbage:
  where the guard was refusing nearly everything.
  A process in that state that allocates nothing more is now told of the room by the net and by nothing sooner.
  Two processes refused every request in 256 MiB paused for 30 to 41 s where they paused for 12 to 21 s.
  What follows a pause is the same, and so are the kills, over 180 s and at the start.
- That is the wait the README already gives: 30 to 45 s for a program that allocates nothing more,
  and up to 2 minutes where the heap was all live for a long time before.
  The garbage of the samples had shortened it wherever next to nothing was available.
  In 256 MiB that was measured, above.
  In 1 GiB it is arithmetic only: once the net has backed off,
  the earlier build still collected every 45 to 60 s for that garbage and would have found a drop within about a minute,
  where the runtime's forced collection now finds it within 2 minutes.
- Where room was left, a cache dropped whole is admitted as soon as before, in 256 MiB and in 1 GiB:
  the net found it at both builds.
- About 1.3 KiB of the 2.0 KiB is the opening of the files.
  By arithmetic, at 100 ms and between two collections of the runtime,
  what is left reaches a hundredth of the total only where the total is under about 230 MiB,
  so reading by the descriptor alone was left undone.
- Of the predictions written before the cells were read, one failed, the dropped cache in 1 GiB, as said above;
  the 9 of 20 kills at the start read as chance by the rule set for them.

## Limits

- The cost of the two builds was not measured one after the other,
  and the control is one run a kernel from 2026-12-01.
  2 runs a cell.
- The benchmark and the profile are from one workstation, cgroup v2, three levels.
  What a sample allocates in the guests was not measured;
  the first pause before the change, 12 to 13 s on 5.4 and 18 to 21 s on 6.8, suggests it differs between them.
- 21 pauses in 20 runs of the build after; 3 runs a cell for the dropped cache, with one process,
  and in 1 GiB with `GOGC` at 100 only.
- All but two of the pauses here were as long as the net's shortest wait.
  A drop with next to nothing available after the net has backed off was not run, in 256 MiB or in 1 GiB:
  by the rule it waits for the runtime's forced collection, up to 2 minutes.
- A cgroup under about 230 MiB with next to nothing available, at 100 ms,
  may still see calls for the garbage of the samples; the cell of 256 MiB did not.
- At 500 ms no such call was made before the change either; nothing is claimed there.
- The pair was not run with `GOGC` off.
