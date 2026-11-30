# 007 — A shorter least gap between the calls to return memory, and when to call

- Status: done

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
- Three variants more, added after the screen:
  - B5: B with a net of 5 s.
  - D: B, with a call judged by what the runtime holds from the system, its total less what it released;
    the gap at least 20 times the last call, doubled after a call that did not help, up to 2 minutes,
    and 30 s at once after such a call that the 30 s rule asked for.
  - E: D with the doubling stopped at 30 s.
- The counters `FreeCalls` and `FreeCallsHelped` in the statistics, to count the calls and those judged to help.
- The all-live heap in 1 GiB, and a cache held past the calls that find it live, then dropped.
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
- [x] The screen on 6.8.
      It kept none of A, B and C: A's calls took two thirds of the quota over a heap that is all live,
      B and C lost the throughput over pointers or the dropped cache. D and E followed, with their unit tests.
- [x] The steady load and the sweep under both gaps, 10 runs each, on 5.4 and 6.8; and under E.
- [x] The burst that does not fit, retained growth and the free heap in pieces under the shorter gap,
      50 runs of the burst and 20 of the others;
      under D 20 runs, and under E 59, stopped at the first kill, in batches of 20 and 39;
      the sweep's burst under E 59, as 10 and 49 stopped at the first kill.
- [x] The processor time of the calls, with a pointer-free heap and with one rich in pointers.
- [x] The owner's choice of the gap, the default margin and the README's `GOMEMLIMIT`;
      the specification, the design, the README and plan 003's runs.

## Verification

- The paced steady load gets at least 95% of its throughput with at most 1% false rejections, or the report says by how much it fails.
- A pair of the sweep keeps false rejections at most 5% and kills at most 5% with the one-sided 95% upper bound, or the report says none does.
- The report gives the processor time the calls take, as a share of one core, for both heaps.
- The report gives the calls a minute and the collector's share of a 300m quota over a futile heap,
  for each variant and plan 006's rule.
- The report gives the time from a dropped cache to the first admission, for each variant, by `TryReserve` and by `Reserve`.

Results, on 5.4 and 6.8 ([report](../research/2026-11-29-calls-to-return-memory.md)):

- The paced steady load over byte slices gets 199.6 to 200.0 of its 200 MiB/s with 0.0% and 0.3% false rejections: met.
  Over a heap of pointers it gets about 30 of 200 MiB/s, as under the rule of plan 006:
  the calls there cost too much to come sooner.
- `GOMEMLIMIT` at 85% with a margin of 10% keeps false rejections at 3.2% and 4.0% and was not killed in 59 runs,
  an upper bound of 4.95%; no other pair meets both. The default pair, 85% and 20%, has 17.9% and 14.1%.
- The collector's time by the runtime's estimate: at most 0.2% of one processor over byte slices;
  over pointers 24% with a gap of one interval, the load's own collections included, and 5% to 6% under the rule kept.
- Over a heap that is all live, for each build: the calls in 3 minutes and the share of the 300m quota the scope used.
  The share is the scope's, from its `cpu.stat`, not the collector's:
  under throttling the runtime's figure exceeded the scope's whole usage.
- From a dropped cache to the first admission, by `TryReserve` and by `Reserve`, for each build.

## Outcome

The guard's rule for its calls to `debug.FreeOSMemory` is build E of the report.
It calls when a sample leaves less room than the garbage the runtime is estimated to hold;
when the room is short of every heap object and no collection has completed for 30 s and a jitter;
and for the first waiting `Reserve` after two samples.
A call is judged by what the runtime holds from the system.
The calls are at least one interval and 20 times the last call apart,
and the gap doubles while they do not help, up to 30 s, by the owner's choice.
`Stats` reports the calls and those that helped.

Against the rule of plan 006, on both kernels:
over a heap that is all live the calls fall from 111 to 140 in 3 minutes to 6,
and the scope's share of a 300m quota from 22% to 28% to 4% to 5% in 256 MiB,
and from 47% to 56% to 8% to 12% in 1 GiB;
the paced steady load over byte slices gets its 200 MiB/s where it got 49;
no enforced run of the kill parts was killed in 59.
The price is a cache dropped by a program that allocates nothing more:
`TryReserve` finds the room about 30 s later where it took about 1 s,
and after calls that did not help a waiting `Reserve` takes 20 to 30 s too.
Plan 003's runs that the calls bear on, `unhelpful`, `stall` and `burst`, ran once on each kernel under it:
a `Reserve` that waits while buffers are made and dropped had a widest gap between two admissions of 0.6 to 0.7 s,
against about 1 s before.
With the scope's limit only, the runtime's growth beyond what was made in one tick rose
from at most 0.01% of the total to 3.13% at the 99th percentile, and its most from 15.6% to 18.8% on 6.8.

The owner kept the default margin of 20% and the README's `GOMEMLIMIT` of 85% on 2026-11-30;
they are chosen again once a pressure level has been measured.

What differs from the plan:
none of A, B and C was kept, and D and E were added;
the share of the quota comes from the cgroup, not from the runtime's figure for the collector;
the 59 runs came in two batches, and under A and D fewer were run;
B, B5 and C ran on 6.8 only.
Not done: retained growth and a free heap in pieces at a margin under 20%,
and two processes in one cgroup under the new rule.
