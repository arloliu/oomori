# 012 — What a sample allocates

- Status: done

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

- [x] A profile of the allocations of one sample, on Linux with three levels.
- [x] The sampler with its buffers reused.
- [x] The benchmark, and the normal case of the cost cells for 600 s on both target kernels.
- [x] The cell `pairpause` of plan 013 with that sampler: how long two processes that are refused everything pause,
      since a guard's own call ended each pause and the garbage of the samples may be what brought it.
- [x] The 5 s cells of the pair (`reclaimpair`) with that sampler, 20 runs on each kernel:
      whether more runs are killed at the start.
      Added after the cell `pairpause`, where 9 of 20 runs were, against 8 of 40 before.
- [x] The cell `drop` of plan 011 with that sampler:
      how long until a cache dropped whole is admitted, since the garbage of the samples brought calls there too.
- [x] The design and the report.

## Predictions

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

## Verification

- The bytes and allocations of one sample, before and after.
- The calls to `debug.FreeOSMemory` by each guard in 600 s of the normal case, short of room,
  and the guards' share of the CPU limit.
- `make test` and the real-kernel tests pass.

## Outcome

- **Built.**
  A sample reads each file into a buffer taken from a pool and parses the bytes (`cgroup.WithText`).
  One sample of three levels allocates 2.0 KiB in 45 allocations where it allocated 25 KiB in 98,
  and takes 30 µs where it took 35 µs.
  The files are still opened by `os.OpenFile`, which is most of what is left;
  reading by the descriptor alone was not tried.
- **Measured** ([report](../research/2026-12-03-what-a-sample-allocates.md)).
  In 600 s of the normal case, short of room,
  each guard called `debug.FreeOSMemory` 2 to 3 times where it called 9 to 13,
  and the guards took 0.7% to 0.9% of the CPU limit where they took 1.0% to 1.4%;
  the two builds were not run one after the other, so of the share only the direction is read.
  Two processes refused every request paused for 30 to 41 s where they paused for 12 to 21 s:
  the garbage of the samples had brought the call that ended a pause, and now the net does.
  The kills of that pair are the same, over 180 s and at the start.
  A cache dropped whole is admitted as soon as before, where room was left.
  With next to nothing available and the net backed off, a drop is by arithmetic found within 2 minutes
  where the earlier build's collections for the samples' garbage would have found it within about one; not measured.
- **Differs from the plan.**
  Two cells were added after the first results, the pair for 5 s and the dropped cache, with how they would be read.
  Of the predictions, the dropped cache in 1 GiB was predicted later and was not:
  the calls that found it were the net's at both builds, not calls for the garbage of the samples.
- **Real kernels.**
  `make test` passes.
  In the guests `vm.sh resolve` gives the same 106 and 96 lines of `OK` as before on 6.8 and 5.4, and none failed;
  in `vm.sh guard rename` the guard follows the new cgroup on both.
  No process of the runs above reported a stale answer or a state other than healthy.
- **Left open.**
  Open questions 19 and 20 of the design, which this plan did not set out to settle.
