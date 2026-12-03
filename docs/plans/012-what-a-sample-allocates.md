# 012 — What a sample allocates

- Status: wip

## Goal

Bring down what one sample of the guard allocates,
so that a guard short of room does not call `debug.FreeOSMemory` to return its own garbage.
[Plan 011](011-net-calls-and-reclaim-gap.md) measured it
([report](../research/2026-12-01-net-backoff-and-reclaim-gap.md)):
one sample of three cgroup levels allocates about 25 KiB in 98 allocations.
At an interval of 100 ms that is a hundredth of 1 GiB in about 42 s,
and in the normal case of the design envelope each guard called 9 to 13 times in 600 s for it.

## Scope

In scope:

- Where the 98 allocations of a sample come from: the reads of the cgroup files, their parsing, the runtime's metrics.
- A sampler that reuses its buffers, measured by the benchmark and by the cost cells of plan 011.

Out of scope:

- The rule by the estimate of the garbage, and its threshold of a hundredth of the total.
- The interval.

Depends on [011-net-calls-and-reclaim-gap.md](011-net-calls-and-reclaim-gap.md),
and comes after [010-memory-limit-that-follows-the-container.md](010-memory-limit-that-follows-the-container.md) by the owner's choice.

## Steps

- [ ] A profile of the allocations of one sample, on Linux with three levels.
- [ ] The sampler with its buffers reused.
- [ ] The benchmark, and the normal case of the cost cells for 600 s on both target kernels.
- [ ] The cell `pairpause` of plan 013 with that sampler: how long two processes that are refused everything pause,
      since a guard's own call ended each pause and the garbage of the samples may be what brought it.
- [ ] The 5 s cells of the pair (`reclaimpair`) with that sampler, 20 runs on each kernel:
      whether more runs are killed at the start.
      Added after the cell `pairpause`, where 9 of 20 runs were, against 8 of 40 before.
- [ ] The cell `drop` of plan 011 with that sampler:
      how long until a cache dropped whole is admitted, since the garbage of the samples brought calls there too.
- [ ] The design and the report.

## Verification

- The bytes and allocations of one sample, before and after.
- The calls to `debug.FreeOSMemory` by each guard in 600 s of the normal case, short of room,
  and the guards' share of the CPU limit.
- `make test` and the real-kernel tests pass.

## How the cells added later are read

Written on 2026-12-03, after the cost cells and the cell `pairpause` were read and before these two were read.

Kills at the start.
Without `Reclaim`, plan 013's build had 6 of 40 runs of 5 s killed on 6.8 and 9 of 40 on 5.4.
The new sampler reads as no different on a kernel where Fisher's exact test of its count against that gives over 0.05:
up to 14 of 40 on 6.8 and 18 of 40 on 5.4.
Above that, the build of plan 013 is run again on the same guest, one after the other, before anything is concluded.
No mechanism is known by which the sampler would change these kills.

The dropped cache, predicted from the rule:

- In 256 MiB, by `TryReserve`: 30 to 45 s, the net's wait, as before (31 to 45 s).
- By `Reserve`, in both sizes: under 1 s, by the waiter's rule, as before.
- In 1 GiB after 100 s all live, by `TryReserve`: longer than the 5 to 33 s of plan 011.
  The calls that found the cache there came for the garbage of the samples, about every 45 s;
  without them the net at its wait of up to 2 minutes, or the runtime's forced collection, finds it:
  up to 2 minutes, and over 33 s in most runs.

## Outcome

Filled in when the plan is done.
