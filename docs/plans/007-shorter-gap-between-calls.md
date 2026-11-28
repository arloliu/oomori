# 007 — A shorter least gap between the calls to return memory

- Status: wip

## Goal

Find out whether calls to `debug.FreeOSMemory` spaced by one interval instead of the stale age
lift the throughput and the false rejections that the rule of plan 006 costs,
at what cost in processor time and kills, and choose the default safety margin and the README's `GOMEMLIMIT` after.
Under the rule of plan 006 the paced steady load gets 49 of its 200 MiB/s:
each call freed about 45 MB of garbage, and the calls came every 1.1 s, the stale age and the call itself.

## Scope

In scope:

- The least gap between two calls lowered from the stale age to one interval; the doubling while calls do not help is kept.
- Plan 004's steady load, flat out and paced, and its sweep, under the two gaps.
- The burst that does not fit, retained growth and the free heap in pieces of plan 006, for the kills.
- The processor time of the calls, from `/cpu/classes/gc/total:cpu-seconds`,
  with the pointer-free heap of the workloads and with a live heap rich in pointers.

Out of scope:

- Other triggers for the calls, and a collection without a return of memory.
- Coordination across processes.

Depends on [006-spare-memory-under-retained-growth.md](006-spare-memory-under-retained-growth.md).

## Steps

- [x] The gap of one interval as a measured variant, tagged `exp/2026-11-28-free-gap-interval`;
      its unit tests follow only if the owner adopts it.
- [x] The collector's processor time on the probe's report line, and a live heap rich in pointers.
- [ ] The steady load and the sweep under both gaps, 10 runs each, on 5.4 and 6.8.
- [ ] The burst that does not fit, retained growth and the free heap in pieces under the shorter gap, 50 runs where a gate is judged.
- [ ] The processor time of the calls, with a pointer-free heap and with one rich in pointers.
- [ ] The owner's choice of the gap, the default margin and the README's `GOMEMLIMIT`; the design, the README and plan 003's runs if they change.

## Verification

- The paced steady load gets at least 95% of its throughput with at most 1% false rejections, or the report says by how much it fails.
- A pair of the sweep keeps false rejections at most 5% and kills at most 5% with the one-sided 95% upper bound, or the report says none does.
- The report gives the processor time the calls take, as a share of one core, for both heaps.

## Outcome

Filled in when the plan is done.
