# What is seen after a drop: a queue dropped from its oldest end, and a drop with no call to `Reclaim`

- Date: 2026-12-04
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library of `4f7d60d`; the probe and the cells of the tag `exp/2026-12-04-drop`

## Question

[Plan 016](../plans/016-what-is-seen-after-a-drop.md) measures two drops that earlier plans left out.

- **The queue.**
  Open question 13 of the [design](../design.md#open-questions):
  [plan 009](../plans/009-pressure-level-and-reclaim.md) found that `Reclaim` sees a run of nodes of 64 bytes dropped whole,
  and does not see every other node dropped.
  A queue dropped from its oldest end was not measured.
- **The drop with no call to `Reclaim`**, with next to nothing available, after the guard's net has backed off to 2 minutes.
  [Plan 012](../plans/012-what-a-sample-allocates.md) left it at the arithmetic: found within 2 minutes.
  By the owner's rule of 2026-12-03 the drop is accepted where it is found within the net's wait and its added share,
  3 minutes, and is a defect to trace where it is found later.

## Method

`kerneltest/guest/vm.sh oom` on each guest, parts `queuedrop` and `droplate`;
each run is the probe in a new transient systemd scope with a memory limit of 1 GiB.

- **`queuedrop`**, 5 runs of each cell on each kernel.
  One process keeps 128 MiB as a list of nodes of 64 bytes, and a queue of 192 MiB of such nodes, 3 145 728 of them.
  The queue is allocated alone, or mixed: a node that stays live is made after each of its nodes.
  Alone the process holds 320 MiB live and reads 347 MiB available; mixed, 512 MiB and 118 MiB.
  The oldest tenth of the queue, 19.2 MiB, or the oldest half, 96 MiB, is dropped, and `Reclaim` is called,
  again after the time it names where it did not collect.
  Then as many nodes are allocated again, in the places of the dropped ones in the queue.
  Under one processor and under 300 millicores; the guard samples every 100 ms with the default margin,
  and `GOMEMLIMIT` is 90% of the limit.
  The probe prints what `Reclaim` returned and how long it held the caller,
  and the usage of the container and the available amount before the call, after it,
  and after the nodes are allocated again.
- **`droplate`**, 6 runs on each kernel:
  the cell `drop` of [plan 011](../plans/011-net-calls-and-reclaim-gap.md) with a longer hold.
  One process holds a cache of 640 MiB in buffers of 1 MiB for 240 s, with a margin of 5% and `GOGC` at 100,
  then drops it, calls nothing, and asks for 512 MiB by `TryReserve` every interval of 100 ms.
  The probe prints the guard's calls and those that helped, at the drop and at the admission;
  how long before the drop the last collection ended;
  and the collections completed since the drop, forced and all, read at the admission before the request is allocated.
  The guard's calls are forced collections, so an unforced one is the runtime's own.

A run of the queue counts where `Reclaim` collected.
A run of the drop counts where the guard had called at least twice while the cache was held and no call had helped.

The plan was written with its predictions and with this reading before the runs.

## Result

All 80 runs of the queue and all 12 of the drop count, and no process was killed.
The level read normal before and after `Reclaim` in every run of the queue.

### The queue

Ranges over the 5 runs of a cell, in MiB;
the usage is the container's, after `Reclaim` against before it,
and after the nodes are allocated again against after `Reclaim`.

| CPU | Queue | Dropped | Kernel | Gain reported | Usage after `Reclaim` | Usage allocated again | `Reclaim` held, ms |
|---|---|---|---|---|---|---|---|
| 1 | alone | 19.2 | 5.4 | 19.5 to 19.7 | −19.7 to −19.4 | +19.8 to +19.9 | 51 to 62 |
| 1 | alone | 19.2 | 6.8 | 19.6 to 19.8 | −19.9 to −19.4 | +19.7 to +20.0 | 51 to 52 |
| 1 | alone | 96 | 5.4 | 98.7 to 99.0 | −98.9 to −98.7 | +99.0 to +99.2 | 53 to 55 |
| 1 | alone | 96 | 6.8 | 98.9 to 99.1 | −99.1 to −98.9 | +99.1 to +99.4 | 53 to 104 |
| 1 | mixed | 19.2 | 5.4 | −0.3 to 0.0 | −0.2 to +0.5 | −0.1 to +0.1 | 76 to 104 |
| 1 | mixed | 19.2 | 6.8 | −0.2 to 0.0 | −0.3 to +0.7 | 0.0 to +0.3 | 80 to 130 |
| 1 | mixed | 96 | 5.4 | −0.4 to 0.0 | −0.2 to +0.5 | −0.1 to +0.2 | 73 to 101 |
| 1 | mixed | 96 | 6.8 | −0.3 to 0.0 | +0.1 to +0.4 | +0.1 to +0.4 | 54 to 101 |
| 0.3 | alone | 19.2 | 5.4 | 19.6 to 19.8 | −19.7 to −19.5 | +19.7 to +19.8 | 200 to 298 |
| 0.3 | alone | 19.2 | 6.8 | 19.5 to 19.8 | −20.1 to −19.3 | +19.8 to +20.3 | 199 to 305 |
| 0.3 | alone | 96 | 5.4 | 99.0 to 99.1 | −99.0 to −98.7 | +99.0 to +99.3 | 191 to 301 |
| 0.3 | alone | 96 | 6.8 | 98.9 to 99.1 | −99.1 to −98.8 | +99.0 to +99.3 | 202 to 295 |
| 0.3 | mixed | 19.2 | 5.4 | −0.3 to −0.1 | +0.1 to +0.3 | −0.1 to 0.0 | 312 to 414 |
| 0.3 | mixed | 19.2 | 6.8 | −0.2 to +0.2 | 0.0 to +0.6 | −0.2 to +0.1 | 314 to 499 |
| 0.3 | mixed | 96 | 5.4 | −0.2 to +0.1 | +0.1 to +0.9 | −0.1 to 0.0 | 314 to 403 |
| 0.3 | mixed | 96 | 6.8 | −0.2 to 0.0 | +0.2 to +0.6 | −0.2 to 0.0 | 308 to 410 |

- **Alone**, `Reclaim` reported the dropped amount and 0.3 to 3.1 MiB more, 2% to 3% of it,
  and the usage of the container fell by as much.
  Allocated again, the nodes raised the usage by as much,
  and the available amount came back to within 0.7 MiB of what it was before the drop.
- **Mixed**, `Reclaim` collected and reported nothing:
  a gain within 0.4 MiB of none, and a usage within 0.9 MiB of unchanged,
  for a tenth of the queue and for half of it alike.
  Allocated again, the nodes raised the usage by 0.4 MiB at most, and the available amount stayed within 0.4 MiB.
- **How long `Reclaim` held its caller.**
  With 320 MiB live before the drop, 51 to 62 ms under one processor, once 104 ms, and 191 to 305 ms under 300 millicores.
  With 512 MiB live before it, 54 to 130 ms and 308 to 499 ms.
  The call waits for the collection and then for a sample taken after it, so they are not the time of the collection alone.
  Under 300 millicores the times gather near 200, 300, 400 and 500 ms.
  The guard sampled every 100 ms and the CPU quota is counted in periods of 100 ms, systemd's default;
  the two were not told apart.
- **Calls that did not collect.**
  76 of the 80 runs collected at the first call.
  4 runs, all mixed under 300 millicores, 2 on each kernel,
  returned without a collection once, in 1 run, or twice, in 3, and collected at the next call:
  411 to 516 ms from the first call to the return of the one that collected.
  Each call that did not collect was followed about 100 ms later by the next, the wait it named.
  The guard counted 2 calls by the end of 35 of the 40 mixed runs, one beside the call that `Reclaim` waited for,
  and 1 in every run alone.
  The reason of each refusal was not traced.

### The drop

Seconds; the collections are those completed between the drop and the admission.

| Kernel | Last collection before the drop | Admitted after the drop | Last collection to admission | Calls while held | That helped | Collections | Forced | Calls after the drop | That helped |
|---|---|---|---|---|---|---|---|---|---|
| 5.4 | 116.9 | 3.2 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 5.4 | 8.0 | 112.2 | 120.2 | 2 | 0 | 2 | 1 | 1 | 1 |
| 5.4 | 1.5 | 118.7 | 120.2 | 2 | 0 | 2 | 1 | 1 | 1 |
| 5.4 | 6.1 | 114.0 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 5.4 | 7.6 | 112.5 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 5.4 | 113.4 | 6.7 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 6.8 | 111.1 | 9.0 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 6.8 | 24.3 | 95.8 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 6.8 | 5.8 | 114.5 | 120.3 | 2 | 0 | 2 | 1 | 1 | 1 |
| 6.8 | 18.1 | 102.0 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 6.8 | 112.3 | 7.8 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |
| 6.8 | 115.8 | 4.3 | 120.1 | 2 | 0 | 2 | 1 | 1 | 1 |

- Every request was admitted, 3.2 to 118.7 s after the drop.
  None came near the 185 s the plan allowed.
- **The admission followed the last collection before the drop by 120.1 to 120.3 s in every run**,
  the 2 minutes after which the Go runtime starts a collection of its own.
  One unforced collection and one forced had completed by the admission, and the guard had made one call, which helped:
  the runtime's collection found the cache, and the guard's call returned it.
- The guard had called twice while the cache was held, and neither call helped, in every run.
- **How long after the drop is where the last collection fell.**
  In 5 runs it ended 111 to 117 s before the drop, and the request was admitted 3 to 9 s after the drop.
  In 7 runs it ended 1.5 to 24.3 s before the drop, and the request was admitted 96 to 119 s after.
  That is 5 and 7 of 12 here and not a rate:
  by the arithmetic the place of the last collection follows from when the guard's second call came,
  and the guard adds a share it draws to the wait before that call.

## The predictions

- **The queue alone: `Reclaim` collects and reports the dropped amount to within 5 MiB; the usage falls by as much,**
  **and rises by as much when the amount is allocated again.**
  Held in 40 of 40 runs: within 3.1 MiB.
- **The queue mixed: a gain within 1 MiB of nothing, the usage within 2 MiB, and under 2 MiB more when allocated again.**
  Held in 40 of 40 runs.
- **`Reclaim` holds its caller under 150 ms under one processor and under 600 ms under 300 millicores;**
  **at most a fifth of the runs need more than one call.**
  Held: 130 ms and 499 ms at most, 516 ms with the calls that did not collect; 4 of 80 runs needed more than one call.
- **The drop: 2 calls while the cache is held, 3 in at most 2 runs, none helping.**
  Held: 2 in all 12.
- **Every request admitted under 20 s after the drop or between 85 and 125 s after it; none to 5 of the 12 under 20 s.**
  Held: 5 under 10 s and 7 between 95 and 119 s.
- **The last collection before the drop to the admission, 118 to 126 s.**
  Held: 120.1 to 120.3 s.
- **2 collections by the admission, one forced:**
  **the runtime's own finds the drop, one call of the guard follows and helps;**
  **the net finds none.**
  Held in 12 of 12.
- **The drop is accepted, and the advice is that a process that sheds calls `Reclaim`.**
  Held.

## Conclusion

- **Which end of a queue is dropped does not decide whether the drop is seen; what was allocated between its nodes does.**
  A queue allocated alone, with nothing else of its size between its nodes,
  gave back its oldest tenth and its oldest half in full:
  `Reclaim` reported the room and the container's usage fell.
  A queue with a node that stays live after each of its own gave back nothing, from its oldest end as from anywhere:
  no gain reported, and no fall in usage.
  Open question 13 put the oldest end between the two cases of plan 009; the two mixes measured gave all and nothing.
- **Room that is not reported is there for objects of the same size.**
  The nodes allocated again went into the freed slots without growing the usage.
  The guard does not count that room: the available amount and the level stay where they were.
- **A reading, not a result: what that means for shedding by the level.**
  The level read normal in every run here, so no run shows it.
  By the above, a process that sheds such a queue because its level is low reads low after the shed too,
  though it can fill the queue again as far without growing.
- **A drop with no call to `Reclaim`, after the net backed off, was found in time.**
  The request was admitted within 2 minutes of the drop in every run, against the 3 the rule allows: it is accepted.
- **The runtime found it, not the net.**
  The runtime's own collection, 2 minutes after the last one, collected the cache, and one call of the guard returned it.
  Read from the code, not printed by the probe: that call was asked for by the guard's estimate of the garbage,
  which counts the free heap; the net asks only where no collection has completed for its wait.
  The net's wait once it has backed off, 2 to 3 minutes without a collection, is not shorter than the runtime's 2,
  so with the runtime's collections on the net did not come first.
- **A process that sheds calls `Reclaim`.**
  In the cells of the queue it returned 51 to 516 ms after it was first called;
  in the cell of the drop, with no call, the room took up to 119 s.

## Limits

- One mix was measured: a live node after every node of the queue.
  Fewer live nodes between were not measured.
  Read from the runtime, not measured: objects of 64 bytes are kept in spans of 8 KiB that hold 128 of them at most,
  fewer where they carry pointers, since their bitmap is kept at the end of the span
  (`internal/runtime/gc/sizeclasses.go` and `runtime/mheap.go`, Go 1.26.8),
  and a span that holds one live object is not returned,
  so far fewer live nodes than one for each node of the queue could hide part or all of a drop.
- The nodes allocated again were of the size of those dropped.
  That the usage did not grow says nothing of a larger request, or of an object of another size.
- No real program's queue was measured.
  Which case a queue is nearer to depends on what else of its size the program allocates while the queue fills.
- The drop was measured with the runtime's collections on.
  The runtime starts none of its own under `GOGC=off`, out of scope by the owner's choice:
  there the net alone finds such a drop, in 2 to 3 minutes by the arithmetic, and that was not run.
- The drop was measured with the guard's own calls on.
  With `WithoutFreeOSMemory` no call of the guard follows the runtime's collection; that was not run.
- One length of hold, 240 s, one size of cache and one margin.
- Why `Reclaim` reports 2% to 3% more than the bytes of the nodes dropped was not traced;
  the part of a span kept for bitmaps, above, would be some of it.
  Nor why calls in 4 runs under 300 millicores returned without a collection.
- The time `Reclaim` holds its caller includes the wait for a sample; the collection alone was not timed.
