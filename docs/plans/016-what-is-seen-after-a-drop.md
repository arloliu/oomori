# 016 — What is seen after a drop

- Status: done

## Goal

Measure two drops that earlier plans left out.

- A queue of small objects dropped from its oldest end,
  the case left by open question 13 of the [design](../design.md#open-questions).
  [Plan 009](009-pressure-level-and-reclaim.md) measured a run of nodes of 64 bytes dropped whole, which `Reclaim` sees,
  and every other node dropped, which it does not.
  The largest queue of the first consumer is of this kind.
- A drop without a call to `Reclaim`, with next to nothing available, after the net has backed off to 2 minutes.
  [Plan 012](012-what-a-sample-allocates.md) left it at the arithmetic: found within 2 minutes.

## Scope

In scope:

- The queue, cell `queuedrop`.
  One process in 1 GiB keeps 128 MiB as a list of nodes of 64 bytes, and a queue of 192 MiB of such nodes.
  The queue is allocated alone, or with a node that stays live made after each of its nodes;
  for each, the oldest tenth, 19 MiB, and the oldest half, 96 MiB, are dropped, then `Reclaim` is called.
  Under one processor and under 300 millicores, as in plan 009.
  The same amount is then allocated again in the places of the dropped nodes,
  to see whether room that was not reported is room all the same.
- The drop, cell `droplate`: the cell `drop` of [plan 011](011-net-calls-and-reclaim-gap.md) in 1 GiB,
  a cache of 640 MiB and a request of 512 MiB asked by `TryReserve` every interval,
  with the cache held 240 s before it is dropped.
  By then the net has called twice and waits 2 to 3 minutes for its next call.

Out of scope, by the owner's choice of 2026-12-03:

- A runtime with `GOGC=off`.
- Reading the cgroup files by a raw descriptor.

Comes after [015-level-that-skips-low.md](015-level-that-skips-low.md) by the owner's choice.

## Steps

- [x] The probe's workload `shed` drops the oldest part of a queue;
      the cells `queuedrop` and `droplate` of the guest script.
- [x] A calibration: each cell once on each kernel.
- [x] Predictions, written before the runs.
- [x] The four cells of the queue, under both CPU limits, 5 runs of each, on both target kernels.
- [x] The drop after the net has backed off, 6 runs, on both target kernels.
- [x] The report, and the design and the README brought up to date.

## Calibration

One run of each cell on each kernel, not a result.

- The queue alone: `Reclaim` reported a gain of the dropped amount,
  19.5 to 19.8 MiB for 19.2 MiB and 98.9 to 99.1 MiB for 96 MiB;
  the usage of the container fell by as much, rose by as much when the amount was allocated again,
  and the available amount came back to within 1 MiB of what it was.
- The queue with a live node after each of its nodes:
  the gain was within 0.4 MiB of nothing and the usage within 1 MiB of unchanged;
  the amount allocated again did not raise the usage, and the available amount stayed where it was.
- `Reclaim` held its caller 54 to 99 ms under one processor and 183 to 404 ms under 300 millicores.
  One run of 16, under 300 millicores, was refused twice before a call collected.
- A first calibration let the slice of the queue grow as the amount was allocated again:
  the slices it outgrew were 67 MiB of garbage beside what was measured.
  The probe now makes the slices whole and allocates again in place; the figures above are from after that.
- The drop: the request was admitted 109 s after the drop on 5.4 and 112 s on 6.8.
  The guard had called twice while the cache was held and called once after, which helped;
  3 collections completed after the drop, one of them forced.
  The probe now also prints how long before the drop the last collection ended,
  the calls that had helped by the drop, and the collections completed by the admission, before the request is allocated.

## Predictions

Written after the calibration and before the runs.

- **The queue alone**, a tenth and a half, under both CPU limits, on both kernels.
  `Reclaim` collects and reports a gain of the dropped amount, to within 5 MiB,
  and the usage of the container falls by as much.
  Allocated again, the amount raises the usage by as much.
- **The queue with a live node after each of its nodes.**
  `Reclaim` collects and reports a gain within 1 MiB of nothing, and the usage stays within 2 MiB.
  Allocated again, the amount raises the usage by under 2 MiB:
  the room is there for nodes of the same size, and is not reported.
- `Reclaim` holds its caller under 150 ms under one processor and under 600 ms under 300 millicores.
  At most a fifth of the runs need more than one call.
- **The drop.**
  The guard calls 2 times while the cache is held, 3 in at most 2 of the 12 runs, and no call helps.
  Every request is admitted, under 20 s after the drop or between 85 and 125 s after it, and none later;
  between none and 5 of the 12 are admitted under 20 s.
  The time from the last collection before the drop to the admission is between 118 and 126 s in every run.
  In every run 2 collections complete by the admission, one of them forced:
  the runtime's own collection, 2 minutes after the last, finds the drop, and one call of the guard follows, which helps.
  The net finds none.
- So the drop is accepted by the owner's rule, and the advice is that a process that sheds calls `Reclaim`.

## Verification

- The queue: what `Reclaim` returns, the usage of the container before and after it,
  and both after the amount is allocated again, for each of the four cells under each CPU limit.
  A run counts where `Reclaim` collected.
  The advice on how to shed a queue follows from it.
- The amount allocated again is nodes of the size of those dropped.
  That the usage does not grow says the room is there for objects of that size; it says nothing of a larger request.
- The drop, by the owner's rule of 2026-12-03, in the [specification](../spec.md).
  The net waits for 2 minutes without a collection once it has backed off, and up to half as much again:
  3 minutes at most.
  A request admitted within 185 s of the drop is found in time:
  the 180 s, and 5 s for the sample, the call itself and the interval at which the request is asked.
  The drop is accepted where every run is.
  A request admitted later, or not within the 300 s of a run, is a defect to trace.
- A run of the drop counts where the guard had called at least twice while the cache was held and no call had helped:
  that is the net backed off.
- What found the drop is read from the collections completed by the admission, before the request is allocated.
  The guard's calls are forced collections, so an unforced one by then is the runtime's own and came first;
  only forced ones, and the net found it.
  The documentation says what found it:
  that a process that sheds calls `Reclaim` or waits for the net, where the net found a drop,
  and that it calls `Reclaim` or waits for the runtime's collection, where the net found none.
- Where the runtime's collection finds every drop, the net's wait of 2 to 3 minutes is not what this cell measures.
  The runtime starts no collection of its own under `GOGC=off`, which is out of scope:
  there the net alone finds such a drop, and the report says so under its limits.

## Outcome

Measured as planned; the [report](../research/2026-12-04-what-is-seen-after-a-drop.md) has the figures.
All 80 runs of the queue and all 12 of the drop count, and no process was killed.
Every prediction held.

- **Open question 13 is settled.**
  A queue dropped from its oldest end is seen in full where it was allocated alone,
  and not at all where a node that stays live was allocated after each of its own.
  What was allocated between its nodes decides it, not the end that is dropped.
- The room that is not reported is there for nodes of the same size: allocated again, they did not raise the usage.
- **The drop with no call to `Reclaim` is accepted.**
  Every request was admitted 3 to 119 s after the drop, against the 185 s allowed,
  and 120.1 to 120.3 s after the last collection before it.
  The runtime's own collection found the cache and one call of the guard returned it; the net found none.
- `Reclaim` held its caller 51 to 130 ms under one processor and 191 to 499 ms under 300 millicores;
  4 of 80 runs, all mixed under 300 millicores, needed more than one call.
- Not measured: fewer live nodes between the queue's than one for each; the queue of a real program;
  the drop under `GOGC=off`, where the net alone finds it, and with `WithoutFreeOSMemory`.
- The design and the README carry the result.
