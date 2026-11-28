# 006 — Spare memory under retained growth, fragmentation and two kernels

- Status: done

## Goal

Find out whether the rule that counts the Go runtime's spare memory as room over-admits,
and fix the rule if it does.
An outside review found that `objects − live` under `GOMEMLIMIT` can be memory that is still reachable:
`live` is what the last collection marked, and every object allocated since counts in `objects`, kept or not.
The workloads of plan 004 dropped their buffers at once, so they could not show it.

## Scope

In scope:

- A workload that keeps what it allocates, all of it or a share, under `GOMEMLIMIT`, with `GOGC` at 100 and off;
  in a scope of its own, and beside a sibling so that the cgroup is the tighter term.
- Three rules side by side: the current one; the free heap alone as spare; no spare.
- The cost of the rule chosen: the fitting burst and the paced steady load of plan 004 again.
- After that: whether a free heap of enough bytes holds one large allocation,
  and two processes on one kernel under cgroup v1 and v2.
- Larger samples where a gate is judged, with the confidence bound in the report.

Out of scope:

- Live heaps of several GiB, which need a larger guest, as in plan 004.
- Coordination across processes.

Depends on [004-oom-experiments-and-defaults.md](004-oom-experiments-and-defaults.md).

## Steps

- [x] A share of kept buffers in the burst workload, and `GOGC` set by a flag.
- [x] Retained growth, killing without the guard: under each of the three rules, 20 runs each, on 5.4 and 6.8.
- [x] Retained growth that fits, with garbage beside it, in shadow: the false rejections of each rule.
- [x] The cost of the rule chosen on the fitting burst and the paced steady load of plan 004.
- [x] One large allocation against a free heap of enough bytes, fragmented and not.
- [x] Two processes under cgroup v1 and v2 on one kernel.
- [x] The rule chosen, its tests, the design and the README; plan 003's runs again if the rule changes.

## Verification

- With retained growth that does not fit, the guarded kill rate is at most 5% under the rule chosen,
  and the report gives the one-sided 95% upper bound of each rate.
- The rule chosen keeps the false rejection rate of the fitting burst and of the paced steady load at most 5%,
  or the report says by how much it fails and the owner decides.
- When the current rule over-admits, the report shows by how much, from the runs.

## Outcome

The rule of plan 004 over-admitted a heap that keeps what it allocates:
with `GOGC` off, 46 of 80 guarded runs were killed.
The free heap counted everywhere over-admitted a large request when the free heap was in pieces and the cgroup bound first:
every such run was killed, with the guard's defaults.
By the owner's choice the guard now counts only the free heap as spare,
and as room only where the Go runtime layer, without it, leaves no more room than the kernel;
none of the runs that had been killed was killed under it
([report](../research/2026-11-28-spare-memory-under-retained-growth.md)).
Plan 003's runs hold under it, and with `GOMEMLIMIT` set and the calls to return memory off a waiting `Reserve` stalls again
([report](../research/2026-11-29-guard-with-bound-spare.md)).

The gate on false rejections fails: 12% to 28% of a fitting burst at `GOMEMLIMIT` 85% with margins of 10% and 20%,
and the paced steady load gets a quarter of its throughput.
The owner chose to keep the rule and to measure a shorter least gap between the calls to return memory first,
in [007-shorter-gap-between-calls.md](007-shorter-gap-between-calls.md), before the default margin and the README's `GOMEMLIMIT` are chosen again.
Two guarded processes in one cgroup are killed in 36% to 48% of runs on 5.4 and 2% to 6% on 6.8, under either version of cgroup;
the shares of `GOMEMLIMIT` remain the remedy.
The larger samples were run where the gates were judged on kills; samples of 100 or more wait for the rule of plan 007.
