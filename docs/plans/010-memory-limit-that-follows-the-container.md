# 010 — A Go memory limit that follows the room of the container

- Status: todo

## Goal

Find out whether a process should lower its Go memory limit as its container fills, and what that costs.
With several processes in one cgroup the fixed limits add up to more than the container holds:
two processes at 90% of the limit each may use 180% of it between them before either collector works harder.
A limit that follows the room of the container tightens a process only when the container is tight.
A share of the limit for each process bounds them too, but it has to be chosen before a process starts:
where the number of processes is not fixed, as with the plugins of the first consumer, no share can be set,
and the limit that follows is the one that needs no count.
This plan measures; oomori does not set `GOMEMLIMIT`, and adopting the result takes a decision of the owner.

## Scope

In scope:

- A variant, built to be measured and not to be merged, that at each sample calls `debug.SetMemoryLimit`
  with the process's own usage plus the room of the cgroup, minus the margin.
- A floor: the limit is never set under the live heap plus a stated allowance.
- A breaker:
  when the collector's share of the processor time passes a stated bound, the variant puts the fixed limit back.
- The variant against fixed limits of 90% each and against shares of the limit, with 2 and 3 processes in one cgroup,
  under the normal case of the design envelope and under 300 millicores.
- What one call to `debug.SetMemoryLimit` costs, and whether it starts a collection at once (unverified).
- Whether the collector's own limit on its processor time holds when the container is throttled (unverified).
- Whether the limits of the processes chase one another: each one's limit moves with the usage of the others.
- A number of processes that changes during the run: one that starts while the others are near their limits.
- The first consumer's configuration under bursts, 90% each asking with `CanAllocate` alone,
  which was killed in about a quarter of the runs of [plan 009](009-pressure-level-and-reclaim.md):
  with the variant, and with processes that shed by the level and call `Reclaim`.

Out of scope:

- Adopting the variant.
- Coordination across processes.

Depends on [009-pressure-level-and-reclaim.md](009-pressure-level-and-reclaim.md),
and comes after [011-net-calls-and-reclaim-gap.md](011-net-calls-and-reclaim-gap.md), which changes a rule of the guard.

## Steps

- [ ] The variant on a branch, with its floor and its breaker, tagged as an experiment.
- [ ] Probe parts: processes in one cgroup that grow in turn, and one that grows while another holds a large live heap.
- [ ] The runs on 5.4 and 6.8, 20 where a kill rate is judged.
- [ ] The report, and the owner's decision.

## Verification

Each is a measurement the report gives, on both target kernels.

- The kill rate, the throughput and the collector's processor time under the variant and under both fixed settings.
- How often the floor held the limit up and how often the breaker opened.
- Whether the limits settled or moved back and forth, as the widest swing of a limit while the load was steady.
- A recommendation; the decision is the owner's.

## Outcome

Filled in when the plan is done.
