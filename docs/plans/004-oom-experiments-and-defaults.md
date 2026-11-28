# 004 — Out-of-memory experiments and default parameters

- Status: done

## Goal

Measure, on both target kernels, how much the guard lowers the rate of out-of-memory kills and how often it rejects without need,
and choose the default parameters from those numbers.

## Scope

In scope:

- Workloads under `kerneltest/` that allocate in bursts with and without the guard.
- The default safety margin and the documented `GOMEMLIMIT` ratio;
  the interval of 100 ms is the owner's choice, reopened only if an experiment here argues against it.
- The open questions in `docs/design.md` that only measurement can settle.

Out of scope:

- New features.
  A finding that needs one becomes its own plan.
- Live heaps of several GiB on the target kernels, deferred by the owner:
  the guests have 4 GiB, and the development machine measured them
  ([report](../research/2026-11-27-free-os-memory-large-heap.md)).
  A claim about such heaps on a target kernel needs a larger guest first.

Depends on [001-real-kernel-harness.md](001-real-kernel-harness.md) and [003-sampler-and-guard.md](003-sampler-and-guard.md).

## Definitions

- **Kill rate**: the share of runs in which the kernel's kill counter of the cgroup increased.
- **Shadow run**: a run in which the guard decides and records, and the workload allocates whatever the decision was.
- **False rejection**: a rejection in a shadow run whose allocation then went ahead,
  where no level's working set reached that level's limit while the allocation was alive.
  The same rejection in an enforcing run cannot be judged, because the allocation never happened.
  A shadow run is used only with a workload that fits its limit when every request is admitted:
  with one that does not, the run is killed like an unguarded one and judges nothing.
  The kill rate is measured on enforcing runs of the workloads that do not fit.
- **False rejection rate**: false rejections divided by all requests, summed over every shadow run of one configuration.

Every decision is recorded with the request size, the reason, what was held, and the reading of each term.
The kill counter is read at the level that enforces the limit as well as at the leaf.

Every experiment records the kernel, the cgroup version, the Go version and the raw data, and runs on both target kernels.

## Steps

- [x] Burst allocation in a cgroup limited to 256 MiB and to 512 MiB, 50 runs with the guard and 50 without
      ([report](../research/2026-11-28-oom-kill-rates.md)): every unguarded run killed, no guarded one.
- [x] A parent tighter than the leaf: parent 256 MiB, leaf unlimited or 1 GiB.
      On the host, where every level is visible, and inside a container, where only the own level is.
      Inside the container, add a sibling that uses memory.
      Same report: the host is covered; the container is a blind spot on cgroup v2 and beside a sibling.
- [x] Page cache: fill it with heavy file reads and writes, then allocate.
      Same report: no rejection, no kill.
- [x] Two processes with their own guards in one cgroup, bursting at the same time.
      Same report: 12 of 20 killed on 5.4 once the guard returned free memory by default; raised with the owner.
- [x] A limit lowered while the process runs, and the process moved to another cgroup.
      Same report: followed within about one interval.
- [x] Parameter sweep: `GOMEMLIMIT` at 75%, 80% and 85% of `TotalMemory`, set through `memlimit`,
      against a safety margin of 10%, 15% and 20%
      ([report](../research/2026-11-28-sweep-steady-and-spare-memory.md)):
      no kill, but 60% to 90% false rejections under the current rule; six pairs pass under the prototype of open question 6.
- [x] Steady load with no real pressure: live heap about half the limit, a high rate of garbage.
      Same report: fails both gates under the current rule, passes them under the prototype.
- [x] `GOMEMLIMIT` unset, and changed while the workload runs.
      Same report: no guarded run killed.
- [x] Memory released before it was written: reserve, allocate without writing, release, wait for a sample,
      reserve again, then write both; with `GOMEMLIMIT` unset, set and the tighter term, and set while a sibling's usage makes the cgroup the tighter term.
      As a control, the same with the memory written before the release.
      Same report: 120 MiB over-admitted where the cgroup is the tighter term, none where `GOMEMLIMIT` is.
- [x] Anonymous memory growing towards an ancestor's limit that the container cannot read, on cgroup v2:
      how far `memory.pressure` rises before the kill, and whether that is early enough to reject on.
      Same report: it stays at 0 until the kill.
- [x] Settle the open questions on double counting, reclaimable garbage, path re-resolution, the margin's base
      and the threshold for a large allocation.
      Settled in `docs/design.md`; the spare memory counts as room, by the owner's decision,
      and plan 003's runs on the target kernels hold with it ([report](../research/2026-11-28-guard-with-spare-memory.md)).
- [x] Write the research reports;
      put the chosen defaults and the measured blind spots in `docs/design.md` and `README.md`.

## Verification

- Without the guard, nearly every burst run is killed; with the guard the kill rate is at most 5%.
- With no pressure, throughput with the guard is at least 95% of the baseline.
- With a tighter parent on the host, the guard uses the parent's limit and the kill rate stays at most 5%.
- Inside a container, the kill rate with a tighter parent and with a sibling is recorded as the measured size of a known blind spot.
- Page cache causes no rejection, and allocating afterwards causes no kill.
- With two guarded processes the kill rate is at most 5%; if not, cross-process coordination is raised with the owner.
- A lowered limit is reflected within 3 sampling intervals, and a process moved to another visible cgroup likewise.
- The sweep yields a combination with a kill rate of at most 5% on the workloads that do not fit,
  and a false rejection rate of at most 5% on the workloads that do.
- The step on unwritten memory says how much a second reservation can over-admit in each of its three settings;
  its control admits nothing it should not; the design's blind spot is updated to the measurement.
- A safety margin of 50% under steady load fails the false rejection gate, which shows the metric can fail.
- Under steady load the false rejection rate is at most 1%.
- These numbers are starting gates.
  When no combination passes, the defaults stay at the starting parameters,
  the report says which gate failed and by how much, and the owner decides what to change.
- Each open question this plan settles ends as a rule in `docs/design.md`.
  When that changes a provisional rule that plan 003 implemented, the verification of plan 003 is run again.
- The anonymous-memory step gives the pressure reading over time up to the kill,
  and `docs/design.md` says whether `memory.pressure` is used as a signal or dropped.

## Outcome

Measured on 5.4 and 6.8, and decided by the owner:

- The guard counts the Go runtime's spare memory as room:
  its free heap, and with `GOMEMLIMIT` set the objects made since the last collection.
  Without it a fitting burst was rejected without need 60% to 90% of the time;
  with it, at most 21%, and a steady load paced under its limit kept all of its throughput.
- It returns free memory to the system by default when the room runs short,
  which raised a burst's admissions about five times.
- Defaults: a margin of 20% of the total, kept; `GOMEMLIMIT` at 85% as the README's example;
  no threshold for a large reservation; `memory.pressure` is not used.
- Gates: every unguarded burst was killed and no guarded one on 6.8, 2 in 100 on 5.4;
  a tighter parent on the host is used; a lowered limit and a move are followed within one interval.
- Blind spots, measured: a parent's limit in a cgroup v2 container, a sibling's usage,
  memory released before it was written, and several processes in one cgroup.
  Two processes failed the gate, up to 12 of 20 killed;
  by the owner's decision each process takes its own share of `GOMEMLIMIT` with a small margin,
  which was never killed in 80 runs, and there is no coordination across processes.
- Not looked at: why counting the spare memory admits a burst that does not fit about 18% more slowly,
  and why two processes differ between the kernels.

Research files:

- [kill rates with and without the guard](../research/2026-11-28-oom-kill-rates.md)
- [margin sweep, steady load and the spare memory](../research/2026-11-28-sweep-steady-and-spare-memory.md)
- [the guard with the spare memory counted](../research/2026-11-28-guard-with-spare-memory.md)
