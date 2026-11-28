# 006 — Spare memory under retained growth, fragmentation and two kernels

- Status: wip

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
- [ ] The rule chosen, its tests, the design and the README; plan 003's runs again if the rule changes.
  In place: the free heap alone, and only where the Go runtime layer binds first, with its tests, the design and the README;
  it fails the gate on false rejections, so the rule, the default pair, plan 003's runs and the larger samples wait for the owner.

## Verification

- With retained growth that does not fit, the guarded kill rate is at most 5% under the rule chosen,
  and the report gives the one-sided 95% upper bound of each rate.
- The rule chosen keeps the false rejection rate of the fitting burst and of the paced steady load at most 5%,
  or the report says by how much it fails and the owner decides.
- When the current rule over-admits, the report shows by how much, from the runs.

## Outcome

Filled in when the plan is done.
