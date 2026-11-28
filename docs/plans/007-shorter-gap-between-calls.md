# 007 — A shorter least gap between the calls to return memory, and when to call

- Status: wip

## Goal

Find out whether calls to `debug.FreeOSMemory` spaced by one interval instead of the stale age
lift the throughput and the false rejections that the rule of plan 006 costs,
at what cost in processor time and kills, and choose the default safety margin and the README's `GOMEMLIMIT` after.
Under the rule of plan 006 the paced steady load gets 49 of its 200 MiB/s:
each call freed about 45 MB of garbage, and the calls came every 1.1 s, the stale age and the call itself.
A shorter gap makes the futile calls dearer: over a live heap of 128 MiB rich in pointers
one call took 100 to 200 ms of wall time under 300 millicores
([report](../research/2026-11-29-sampler-under-cpu-quota.md)),
and a call for a room short of every heap object runs though the heap be all live.
So the plan also compares when to call and how to judge a call.

## Scope

In scope:

- Three variants against the rule of plan 006:
  - A: the least gap lowered from the stale age to one interval; the doubling while calls do not help is kept.
  - B: A, and a call when the room is short of the estimated garbage,
    the heap objects beyond the last collection's live heap and the free heap;
    short of every heap object only once no collection completed for 30 s, or the gap, and a jitter of up to 3 s;
    a call judged by what the runtime released during it, at least a hundredth of the total,
    and an admission no longer resets the gap.
  - C: B, and the gap at least ten times the last call.
- A screen on 6.8: the steady load and its live heap of pointers under B and C;
  a live heap of pointers that leaves no room for any request under 300 millicores, every call futile,
  under A, B, C and plan 006's rule;
  and a cache live at the last collection, dropped, then a request by `TryReserve` and by `Reserve`, GOGC 100 and off,
  under A, B and C.
- Plan 004's steady load, flat out and paced, and its sweep, under the two gaps and the variant the screen keeps.
- The burst that does not fit, retained growth and the free heap in pieces of plan 006, for the kills.
- The processor time of the calls, from `/cpu/classes/gc/total:cpu-seconds`,
  with the pointer-free heap of the workloads and with a live heap rich in pointers.

Out of scope:

- A collection without a return of memory.
- A call only after a rejection since the last call, and a cap on the calls' processor time apart from the gap.
- Coordination across processes.

Depends on [006-spare-memory-under-retained-growth.md](006-spare-memory-under-retained-growth.md).

## Steps

- [x] The gap of one interval as a measured variant, tagged `exp/2026-11-28-free-gap-interval`;
      its unit tests follow only if the owner adopts it.
- [x] The collector's processor time on the probe's report line, and a live heap rich in pointers.
- [x] Variants B and C with their unit tests, tagged `exp/2026-11-29-free-estimate` and `exp/2026-11-29-free-floor`,
      on a probe with a futile heap under 300 millicores and a dropped cache;
      A again on it, tagged `exp/2026-11-29-free-gap-interval`.
- [ ] The screen on 6.8.
- [ ] The steady load and the sweep under both gaps, 10 runs each, on 5.4 and 6.8; and under the variant the screen keeps.
- [ ] The burst that does not fit, retained growth and the free heap in pieces under the shorter gap, 50 runs where a gate is judged;
      under the variant the screen keeps, 59 runs, stopped at the first kill, where a gate is judged.
- [ ] The processor time of the calls, with a pointer-free heap and with one rich in pointers.
- [ ] The owner's choice of the gap, the default margin and the README's `GOMEMLIMIT`; the design, the README and plan 003's runs if they change.

## Verification

- The paced steady load gets at least 95% of its throughput with at most 1% false rejections, or the report says by how much it fails.
- A pair of the sweep keeps false rejections at most 5% and kills at most 5% with the one-sided 95% upper bound, or the report says none does.
- The report gives the processor time the calls take, as a share of one core, for both heaps.
- The report gives the calls a minute and the collector's share of a 300m quota over a futile heap,
  for each variant and plan 006's rule.
- The report gives the time from a dropped cache to the first admission, for each variant, by `TryReserve` and by `Reserve`.

## Outcome

Filled in when the plan is done.
