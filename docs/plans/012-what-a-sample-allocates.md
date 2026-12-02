# 012 — What a sample allocates

- Status: todo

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
- [ ] The design and the report.

## Verification

- The bytes and allocations of one sample, before and after.
- The calls to `debug.FreeOSMemory` by each guard in 600 s of the normal case, short of room,
  and the guards' share of the CPU limit.
- `make test` and the real-kernel tests pass.

## Outcome

Filled in when the plan is done.
