# 011 — The calls for the net, and the gap before a reclaim

- Status: todo

## Goal

Bring the guard's cost under the aims of the [specification](../spec.md) where memory is short over heaps that are all live,
and keep a call to reclaim from waiting on the guard's own calls.
[Plan 009](009-pressure-level-and-reclaim.md) measured both
([report](../research/2026-11-30-pressure-level-and-reclaim.md)):
in the costliest 10 s the guards took 15% to 16% of the CPU limit in the stress test and 4.3% to 4.7% in the normal case,
against aims of 5% and 2%,
and a `Reclaim` after a call of the guard's own over a large heap under 300 millicores waited 3.5 to 8.5 s.

## Scope

In scope:

- The net, the call a guard makes when the room is short of every heap object and no collection has completed for 30 s.
  Spread apart, the calls of plan 009's runs average 4.9% to 5.8% in the stress test, so spreading alone does not meet the aim there.
  Measured: a longer period, a period that grows while the calls do not help, and a jitter wide enough to spread processes that start together.
- What a longer net costs the case it exists for: a cache dropped after the last collection, found about 30 s later today.
- The gap before a reclaim.
  `Reclaim` is refused for 20 times as long as the last call took, whoever asked for that call.
  Measured: a `Reclaim` held back only by the calls that `Reclaim` asked for, and a shorter gap after the guard's own.
- The criterion itself: whether the cost is judged over any 10 s or over a longer time is the owner's to say, once the numbers are in.

Out of scope:

- The rule by the estimate of the garbage, and the judgment of a call.
- Coordination across processes.

Depends on [009-pressure-level-and-reclaim.md](009-pressure-level-and-reclaim.md).

## Steps

- [ ] The variants on a branch, tagged as experiments.
- [ ] The cost cells of plan 009 under each variant, with processes started together and started apart.
- [ ] The reclaim cells of plan 009 with every other small object dropped, under each variant.
- [ ] The dropped cache of plan 007 under each variant.
- [ ] The kill runs, 20 for each change to a rule.
- [ ] The report; the owner's choice; the specification, the design, the README and Godoc.

## Verification

Each is a measurement the report gives, on both target kernels.

- The guards' share of the CPU limit in the costliest 10 s and over the run, in the stress test and in the normal case.
- How long after a drop a `Reclaim` collected, and how often its first call was refused.
- How long a dropped cache waited for its room.
- The kill rate of the existing runs, no worse than before.

## Outcome

Filled in when the plan is done.
