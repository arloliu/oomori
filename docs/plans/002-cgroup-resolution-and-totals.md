# 002 — cgroup resolution, total memory and available memory

- Status: todo

## Goal

oomori resolves the cgroup of the process on cgroup v1 and v2, reads every visible level,
and exposes `TotalMemory` and `AvailableMemory` on Linux.

## Scope

In scope:

- Path resolution from `/proc/self/cgroup` and `/proc/self/mountinfo`.
- Reading limit, usage and inactive file pages per level, and `MemTotal` and `MemAvailable` from `/proc/meminfo`.
- The two exported functions, as defined in `docs/design.md`.

Out of scope:

- The sampler, the snapshot and the `Guard`, which are in [003-sampler-and-guard.md](003-sampler-and-guard.md).
- Windows and macOS, which are in [005-windows-macos-host-memory.md](005-windows-macos-host-memory.md).

Depends on [001-real-kernel-harness.md](001-real-kernel-harness.md) for what a cgroup v2 container can see.

## Steps

- [ ] Parsers for `/proc/self/cgroup`, mountinfo, `memory.stat`, the limit and usage files, and `/proc/meminfo`.
      Each takes a reader or a directory, has a fuzz target, and has fixtures named after the kernel they came from.
- [ ] Path resolution: cgroup v1, cgroup v2, mixed, inside a container, a systemd service, a covered mount point.
- [ ] Level reading with both "no limit" values, overflow guards, and usage above the limit.
- [ ] `TotalMemory`: no cgroup, limit above the memory of the machine, v1 unlimited, v2 `max`, ancestor tighter than leaf.
- [ ] `AvailableMemory`: the same cases, plus page cache excluded from usage.
- [ ] Ask the owner whether `memory.high` counts as a limit and whether swap counts as available;
      `docs/design.md` has the recommendations.
- [ ] The upper bound supplied through an environment variable, for both functions, as `docs/design.md` describes it:
      settle the name of the variable, the format of the value and the handling of a value that is not a number.
- [ ] Add oomori's functions to the real-kernel `automemlimit` comparison from plan 001.
- [ ] Godoc, `doc.go` and `README.md` for the exported functions.

## Verification

- Unit tests on fixture trees pass on any host:
  every layout resolves to the right number of levels and the right tightest level,
  and both functions return the expected number in every case.
- Every parser has a fuzz target that runs clean.
- On both target kernels, `TotalMemory` gives the right answer in every scenario of the `automemlimit` comparison.
- The comparison says whether `automemlimit` v1.0.2 alone would have been enough.
- With an upper bound supplied by the caller, both functions return the lesser of the bound and what they read.
  An absent bound changes nothing.
  A value that is not a number is handled the way this plan settles, and never ignored silently.

## Outcome

Filled in when the plan is done.
