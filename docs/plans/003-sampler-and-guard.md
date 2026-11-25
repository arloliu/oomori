# 003 — Sampler, snapshot and the guard's query path

- Status: todo

## Goal

A `Guard` answers `Available`, `CanAllocate` and `TryReserve` from an atomic snapshot that a background sampler refreshes,
at a cost low enough to ask once per message.

## Scope

In scope:

- The sampler, the snapshot, the reserved counter, `New`, `Close`, `Stats`.
- Reading the Go runtime through `runtime/metrics`.
- Measuring the cost of sampling and of the query path.

Out of scope:

- Choosing the default parameters and the out-of-memory experiments,
  which are in [004-oom-experiments-and-defaults.md](004-oom-experiments-and-defaults.md).

Depends on [002-cgroup-resolution-and-totals.md](002-cgroup-resolution-and-totals.md).

## Steps

- [ ] Sampler goroutine scoped to a context; a failed read never panics and is visible in `Stats`.
- [ ] Snapshot holding the budget; `reserved` as a separate atomic counter; compare-and-swap in `TryReserve`.
- [ ] Policy for a stale snapshot, following the recommendation in `docs/design.md` unless measurement says otherwise.
- [ ] The upper bound supplied by the caller as an option of `New`,
      combined with the environment variable from plan 002 by taking the least.
- [ ] The slow path for a large allocation: a synchronous re-read above a configurable threshold.
      Its default is chosen in plan 004.
- [ ] Blocking `Reserve`: settle who wakes a waiting caller and in what order, then implement it;
      or agree with the owner to leave it out of the first release.
- [ ] Sampling cost: a hierarchy five levels deep, intervals of 100 ms and 250 ms,
      reopening the files against keeping them open and using `pread`.
- [ ] Query path benchmarks: `CanAllocate`, and `TryReserve` with `Release`, from 1 to 64 goroutines.
- [ ] Go runtime signal: the sampled `runtime/metrics` values against a synchronous `metrics.Read` at query time,
      under bursts of allocation; the cost of `metrics.Read`.
- [ ] Write the research reports and update `docs/design.md`, `README.md` and `doc.go`.

## Verification

- The sampler uses less than 1% of one core, and one sample takes less than 1 ms.
  These thresholds are adjusted to what is measured, with the reason recorded.
- `Available` and `CanAllocate` allocate nothing and take single-digit nanoseconds.
- `TryReserve` does not degrade noticeably at 64 goroutines.
- The lag of the sampled Go runtime values stays within the safety margin.
  If it does not, the test is repeated with a shorter interval or a synchronous read for large allocations.
- The query path meets `.agents/rules/600-perf-sec.md`: no file read, no system call, no lock, no garbage collection.
- A guard given an upper bound never reports more room than the bound allows,
  whichever of the option and the environment variable is lower.

## Outcome

Filled in when the plan is done.
