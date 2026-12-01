# 011 — The calls for the net, and the gap before a reclaim

- Status: done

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

- [x] The variants on a branch, tagged as experiments.
- [x] The cost cells of plan 009 under each variant, for 600 s, with processes started together.
- [x] The reclaim cells of plan 009 with every other small object dropped, and one after calls of the net.
- [x] The dropped cache of plan 007 under each variant.
- [x] The kill runs, 20 for each enforced cell, at the build that is merged.
- [x] The report; the owner's choice; the specification, the design, the README and Godoc.

## Verification

Each is a measurement the report gives, on both target kernels.

- The guards' share of the CPU limit in the costliest 10 s and over the run, in the stress test and in the normal case.
- How long after a drop a `Reclaim` collected, and how often its first call was refused.
- How long a dropped cache waited for its room.
- The kill rate of the existing runs, no worse than before.

## Outcome

Built and merged, by the owner's choice of 2026-12-02
([report](../research/2026-12-01-net-backoff-and-reclaim-gap.md)):

- The net's wait doubles after each call of its own, from 30 s to 2 minutes, for as long as the room stays short,
  and up to half the wait is added by a share drawn for each collection seen.
  In the stress test the guards' cost fell from 4.9% to 5.5% of the CPU limit to 1.9% to 2.6%,
  and in the normal case from 1.6% to 1.8% to 1.0% to 1.4%.
- `Reclaim` is held for 20 times a call only by a call that a `Reclaim` waited for.
  Its first call collected in 50 of 50 runs, against 5 of 50.
- The cost is judged over the run and against the same processes without a guard, no longer over any 10 s:
  the runtime's forced collection alone takes 15% to 16% of the limit in one 10 s of the stress test.
- No enforced run of the gate was killed, in 20 runs of each cell on each kernel.

How it differs from the plan:

- Two variants were built, both with a wait that grows; a net with a longer fixed period was not.
  The first returned to 30 s after a call that helped,
  and in the normal case calls that returned the guard's own garbage kept it there;
  the second, the one merged, returns to 30 s when the room is no longer short.
- Processes started apart were not run.
- The reclaim cells were run at the first variant only; the second has the same code for `Reclaim`.
- A cache dropped whole waits longer in a program that only asks:
  31 to 45 s, and up to 2 minutes after a long time all live.
- In 9 runs the host took the guest's processors for 20 to 80 s;
  those runs are left out, and the report says how they were told apart.

Found and left to [plan 012](012-what-a-sample-allocates.md):
one sample allocates about 25 KiB, and short of room a guard sampling every 100 ms calls about every 45 s to return it.
