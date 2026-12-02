# 010 — A Go memory limit that follows the room of the container

- Status: done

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
  It lives in the probe; the library is not changed.
- A floor: the limit is never set under the live heap plus a stated allowance.
- A breaker:
  when the collector's share of the processor time passes a stated bound, the variant puts the fixed limit back.
- The variant against fixed limits of 90% each and against shares of the limit, with 2 and 3 processes in one cgroup,
  under the normal case of the design envelope and under 300 millicores.
- What one call to `debug.SetMemoryLimit` costs.
  It takes the heap lock and does not stop the world, and returns at once when the value is unchanged (read, Go 1.26.8).
  It moves the trigger and starts no collection (read):
  a process that allocates nothing does not collect under a lower limit,
  which is the state of the first consumer's configuration after its first burst.
- Whether the collector's own limit on its processor time holds when the container is throttled.
  That limit is half of `GOMAXPROCS`, and under a CPU quota `GOMAXPROCS` is the quota rounded up and at least 2 (read):
  under 300 millicores the collector may take a whole processor before the runtime stops it, more than the quota.
  The breaker therefore measures against the quota, and the probe prints `GOMAXPROCS`.
- What the formula does, before any run.
  A process's own usage plus the room of the cgroup is the limit of the cgroup less what the others use:
  a process that holds a large live heap beside one that grows is pushed under its live heap,
  so the floor and the breaker are its usual path, not an exception.
  That cell runs first, under 300 millicores; if the holder's collector fails requirement 11 there, the rest is not run.
- What the variant does to the guard.
  The guard subtracts its margin from `GOMEMLIMIT` as well, so its Go runtime layer becomes the room of the cgroup less a second margin,
  the same number in every process.
  A control with the fixed limit and the margin raised to match tells fewer kills from a larger margin;
  the probe prints the limit, the tightest layer and what is held.
- The first consumer's cells with a call to `Reclaim` after a refusal, the case plan 009 left unmeasured,
  with the requests admitted beside the kills.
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

- [x] The variant on a branch, with its floor and its breaker, tagged as an experiment.
- [x] Probe parts: processes in one cgroup that grow in turn, and one that grows while another holds a large live heap.
- [x] The runs on 5.4 and 6.8, 20 where a kill rate is judged.
- [x] The report, and the owner's decision.

## Verification

Each is a measurement the report gives, on both target kernels.

- The kill rate, the throughput and the collector's processor time under the variant and under both fixed settings.
- How often the floor held the limit up and how often the breaker opened.
- Whether the limits settled or moved back and forth, as the widest swing of a limit while the load was steady.
- A recommendation; the decision is the owner's.

## Outcome

Measured and not adopted, by the owner's choice of 2026-12-02
([report](../research/2026-12-02-memory-limit-that-follows-the-container.md)).
The variant lives in the probe and under its tags; the library is unchanged.

- The limit that follows did not lower the kills of the first consumer's burst:
  2 to 4 of 20 against 2 to 5 with two processes, and 20 of 20 with three under either limit.
- Beside a process that holds a large live heap the guard's budget became the room less two margins.
  Under 300 millicores both processes were refused for most of the run;
  under one processor the scope took 63% to 72% more processor time, from the guard's own calls to return memory.
- A call to `debug.SetMemoryLimit` took under 1 µs.

How it differs from the plan:

- The arm with a share of the limit for each process was not run, and the variant was run with its margin subtracted only.
- Whether the collector's own limit on its processor time holds under a quota is not answered:
  `GOMAXPROCS` was not kept in the result files.
- A control that reserves was added to the consumer's cells.

Found and left to [plan 013](013-large-requests-from-several-processes.md):
a call to `Reclaim` after a refusal does not keep the first consumer's burst alive.
Asking alone every run was killed, and reserving 8 to 10 of 20 with two processes;
without the call the burst lives by admitting nearly nothing after its first requests.
