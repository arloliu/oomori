# 004 — Out-of-memory experiments and default parameters

- Status: todo

## Goal

Measure, on both target kernels, how much the guard lowers the rate of out-of-memory kills and how often it rejects without need,
and choose the default parameters from those numbers.

## Scope

In scope:

- Workloads under `kerneltest/` that allocate in bursts with and without the guard.
- The default sampling interval and safety margin, and the documented `GOMEMLIMIT` ratio.
- The open questions in `docs/design.md` that only measurement can settle.

Out of scope:

- New features.
  A finding that needs one becomes its own plan.

Depends on [001-real-kernel-harness.md](001-real-kernel-harness.md) and [003-sampler-and-guard.md](003-sampler-and-guard.md).

## Definitions

- **Kill rate**: the share of runs in which the kernel's kill counter of the cgroup increased.
- **False rejection**: the guard rejected, yet the peak usage over that period stayed below limit × (1 − safety margin).

Every experiment records the kernel, the cgroup version, the Go version and the raw data, and runs on both target kernels.

## Steps

- [ ] Burst allocation in a cgroup limited to 256 MiB and to 512 MiB, 50 runs with the guard and 50 without.
- [ ] A parent tighter than the leaf: parent 256 MiB, leaf unlimited or 1 GiB.
      On the host, where every level is visible, and inside a container, where only the own level is.
      Inside the container, add a sibling that uses memory.
- [ ] Page cache: fill it with heavy file reads and writes, then allocate.
- [ ] Two processes with their own guards in one cgroup, bursting at the same time.
- [ ] A limit lowered while the process runs, and the process moved to another cgroup.
- [ ] Parameter sweep: `GOMEMLIMIT` at 75%, 80% and 85% of `TotalMemory`, set through `memlimit`,
      against a safety margin of 10%, 15% and 20%.
- [ ] Steady load with no real pressure: live heap about half the limit, a high rate of garbage.
- [ ] Anonymous memory growing towards an ancestor's limit that the container cannot read, on cgroup v2:
      how far `memory.pressure` rises before the kill, and whether that is early enough to reject on.
- [ ] Settle the open questions on double counting, reclaimable garbage, path re-resolution, the margin's base
      and the threshold for a large allocation.
- [ ] Write the research reports;
      put the chosen defaults and the measured blind spots in `docs/design.md` and `README.md`.

## Verification

- Without the guard, nearly every burst run is killed; with the guard the kill rate is at most 5%.
- With no pressure, throughput with the guard is at least 95% of the baseline.
- With a tighter parent on the host, the guard uses the parent's limit and the kill rate stays at most 5%.
- Inside a container, the kill rate with a tighter parent and with a sibling is recorded as the measured size of a known blind spot.
- Page cache causes no rejection, and allocating afterwards causes no kill.
- With two guarded processes the kill rate is at most 5%; if not, cross-process coordination is raised with the owner.
- A changed limit is reflected within a few sampling intervals.
- The sweep yields a combination where both the kill rate and the false rejection rate are acceptable.
- Under steady load the false rejection rate is close to zero.
- The anonymous-memory step gives the pressure reading over time up to the kill,
  and `docs/design.md` says whether `memory.pressure` is used as a signal or dropped.

## Outcome

Filled in when the plan is done.
