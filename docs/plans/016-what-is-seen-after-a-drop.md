# 016 — What is seen after a drop

- Status: todo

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

- The cell of plan 009: one process in 1 GiB that keeps 128 MiB as a list of nodes of 64 bytes.
  The queue allocated alone, and allocated among other objects that stay live;
  for each, the oldest tenth and the oldest half dropped, then `Reclaim`.
- The cell `drop` of [plan 011](011-net-calls-and-reclaim-gap.md), made after the net has backed off.

Out of scope, by the owner's choice of 2026-12-03:

- A runtime with `GOGC=off`.
- Reading the cgroup files by a raw descriptor.

Comes after [015-level-that-skips-low.md](015-level-that-skips-low.md) by the owner's choice.

## Steps

- [ ] Predictions, written before the runs.
- [ ] The four cells of the queue, on both target kernels.
- [ ] The drop after the net has backed off, on both target kernels.
- [ ] The report, and the design and the README brought up to date.

## Verification

- The queue: what `Reclaim` returns and what `Reclaimed` reports, for each of the four cells;
  the advice on how to shed a queue follows from it.
- The drop, by the owner's rule of 2026-12-03, in the [specification](../spec.md):
  found within the net's wait and what the jitter adds to it, it is accepted,
  and the documentation says that a process that sheds calls `Reclaim` or waits for the net.
  Found later, it is a defect to trace.

## Outcome
