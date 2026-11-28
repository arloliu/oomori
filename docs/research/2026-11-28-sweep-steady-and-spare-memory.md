# Margin sweep, steady load and the Go runtime's spare memory

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest;
  both under QEMU with KVM, 4 GiB, 2 processors, no swap
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8; Docker 26.1.3 on 5.4 and 29.1.3 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the current rule at `59a3a4a`, which returns free memory by default since `f39e429`;
  the prototype at `7ab819a` on the branch `exp/q6-reclaim`, the current rule with one change, below;
  the second two-process run at `a4c76e7` and `64ef216`, the same rules with the shares added to the part;
  the pressure part again at `10cdd13`, which counts its kills

Superseded in part: the prototype over-admits a heap that keeps what it allocates, and a free heap in pieces, as [2026-11-28-spare-memory-under-retained-growth.md](2026-11-28-spare-memory-under-retained-growth.md) reports.

## Questions

The rest of plan 004:

1. Which pair of `GOMEMLIMIT` ratio and safety margin keeps the kill rate of a burst that does not fit at most 5%,
   and the false rejection rate of one that fits at most 5%?
2. Under a steady load with no real pressure, is the throughput with the guard at least 95% of the baseline,
   and the false rejection rate at most 1%?
   A margin of 50% must fail that gate, to show the metric can fail.
3. Is a burst still guarded when `GOMEMLIMIT` is set while it runs?
4. How much does a second reservation over-admit after a first one was released before its memory was written?
5. On cgroup v2, how far does `memory.pressure` rise before a container is killed under a limit it cannot see?
6. Open question 6 of the design: should the Go runtime's spare memory count as room?
7. Do two processes in one cgroup stay unkilled when each sets `GOMEMLIMIT` to its own share of the limit?

## The prototype

Memory the Go runtime holds and will reuse before it asks the system for more
counts as used in every term the kernel reports.
The prototype calls it spare: the free heap the runtime has not returned, `/memory/classes/heap/free`,
and, only with `GOMEMLIMIT` set, the objects made since the last collection,
`/memory/classes/heap/objects` minus `/gc/heap/live`,
because the runtime collects before the heap grows past the limit.
Without `GOMEMLIMIT` the runtime may grow the heap to twice the live heap first, so the objects are not spare then.
The spare is added to the raw available amount, capped at the total,
and subtracted from what the Go runtime layer counts as used.

## Method

`kerneltest/guest/vm.sh oom PART...` runs `kerneltest/guest/oom.sh` as root in the guest, as in the
[kill-rate report](2026-11-28-oom-kill-rates.md); a run counts as killed when `oom_kill` in `/proc/vmstat` rose during it.
Every part ran once with each rule on each kernel.

- Sweep: a scope of 256 MiB;
  `GOMEMLIMIT` at 75%, 80% and 85% of `TotalMemory`, against margins of 10%, 15% and 20%; 10 runs each.
  The burst that does not fit is that of the kill-rate report, 8 goroutines asking for 16 to 32 MiB each, enforcing.
  The burst that fits has 4 goroutines asking for 12 to 24 MiB each, in shadow, and is never killed without the guard.
- Steady: a scope of 256 MiB, `GOMEMLIMIT` at 90%, a live buffer of 128 MiB,
  and 2 goroutines that allocate and drop 1 MiB buffers, flat out or paced to 200 MiB/s together;
  margins of 20% and 50%, enforcing and in shadow; 10 runs each.
  Flat out, the load is killed without the guard, so only its enforcing runs count;
  paced, it fits, and its shadow runs judge the rejections.
- `GOMEMLIMIT` set during the run: the burst that does not fit, with `GOMEMLIMIT` set to 50% after 2 s; 20 runs.
- Unwritten: one reservation of 120 MiB, allocated without writing and released;
  after three intervals a second reservation of 120 MiB, then both buffers written.
  In a scope of 256 MiB with `GOMEMLIMIT` unset and at 90%,
  and in one of 512 MiB beside a sibling that holds 256 MiB, with `GOMEMLIMIT` at 90%;
  as a control, the first buffer written before its release; 20 runs each.
- Pressure, cgroup v2 only: a container under a slice of 256 MiB that it cannot see allocates and keeps 1 MiB every 20 ms,
  reading its own `memory.current` and `memory.pressure` every 100 ms; 3 runs.
- Two processes: the part of the kill-rate report, run twice more on each kernel with each rule;
  in the second run, also with each probe setting `GOMEMLIMIT` to 40% of the limit and a margin of 5%; 20 runs each.
  The second run also restored the raw output of the current rule's burst, parent and two-process parts,
  which the first had overwritten; its burst and parent results match the kill-rate report's.

## Result

### Sweep

Kills of the burst that does not fit, and false rejections of the one that fits, as a share of its requests:

| `GOMEMLIMIT`, margin | Kills, both rules and kernels | False rejections, current: 6.8, 5.4 | False rejections, prototype: 6.8, 5.4 |
|---|---|---|---|
| 75%, 10% | 0 of 40 | 83%, 80% | 1.4%, 1.2% |
| 75%, 15% | 0 of 40 | 86%, 86% | 7.5%, 8.8% |
| 75%, 20% | 0 of 40 | 90%, 90% | 21%, 20% |
| 80%, 10% | 0 of 40 | 75%, 70% | 0.1%, 0.2% |
| 80%, 15% | 0 of 40 | 82%, 81% | 0.7%, 1.6% |
| 80%, 20% | 0 of 40 | 87%, 86% | 9.0%, 7.6% |
| 85%, 10% | 0 of 40 | 63%, 60% | 0%, 0% |
| 85%, 15% | 0 of 40 | 73%, 71% | 0.05%, 0% |
| 85%, 20% | 0 of 40 | 83%, 79% | 0.9%, 1.2% |

Under the current rule no pair passes the gate on false rejections.
Under the prototype six of the nine pass it on both kernels; 75% with 15% or 20%, and 80% with 20%, fail it.
The burst that does not fit was admitted at 129 to 180 MiB/s under the current rule,
and at 193 to 330 MiB/s under the prototype.

### Steady load

| Load, margin | Without the guard | Current: MiB/s, false rejections | Prototype: MiB/s, false rejections |
|---|---|---|---|
| flat out, 20% | killed in 37 of 40 | 80, not judged | 441 to 446, not judged |
| flat out, 50% | | 19.5, not judged | 19.5, not judged |
| paced to 200 MiB/s, 20% | 200, no kill | 49, 76% | 200, 0% |
| paced to 200 MiB/s, 50% | | 3, 98% | 3, 98% |

Rows are the same on both kernels within 1%; no enforcing run was killed.
Under the current rule the paced load gets a quarter of its throughput with a margin of 20%, failing both gates;
under the prototype it gets all of it with no rejection.
A margin of 50% fails the gate under either rule.

### `GOMEMLIMIT` set during the run

Without the guard all 20 runs were killed on each kernel; with it none, under either rule.
The guard admitted 112 to 114 MiB/s under the current rule and 73 to 76 MiB/s under the prototype.

### Unwritten memory

| Setting | First buffer unwritten: second admitted | Written first: second admitted |
|---|---|---|
| `GOMEMLIMIT` unset, scope of 256 MiB | 20 of 20 | 0 of 20 |
| `GOMEMLIMIT` at 90%, scope of 256 MiB | 0 of 20 | 0 of 20 |
| `GOMEMLIMIT` at 90%, beside the sibling | 20 of 20 | 0 of 20 |

The same under both rules and on both kernels; no run was killed, since 240 MiB fit in either scope.
A second admission is an over-admission of the whole first buffer, 120 MiB.
With `GOMEMLIMIT` set, the Go runtime layer counts the unwritten buffer, since the runtime has mapped it,
and is the tighter term in the scope of its own;
beside the sibling the cgroup is the tighter term, and it does not see the unwritten memory.

### Pressure

In all 3 runs on 6.8, `memory.pressure` read `some` and `full` at 0 with a stall total of 0
from the start to the last reading, 5 s in at 251 MiB held and `memory.current` at 254 MiB;
the container was killed then.
Run again with the kills counted, each of 3 more runs ended with `docker run` exiting 137 and `oom_kill` up by 1,
and again no reading above 0.
With no swap and nothing but anonymous memory, the kernel has nothing to reclaim, does not stall, and kills.

### The prototype on the parts of the kill-rate report

| Case | Current: kills | Prototype: kills |
|---|---|---|
| burst, 256 MiB and 512 MiB, 6.8 | 0 of 100 | 0 of 100 |
| burst, 256 MiB and 512 MiB, 5.4 | 0 of 100 | 2 of 100 |
| parent on the host, both kernels | 0 of 80 | 0 of 80 |
| container under the parent, 6.8; 5.4 | 40 of 40; 0 of 40 | 40 of 40; 0 of 40 |
| container beside the sibling, both kernels | 40 of 40 | 40 of 40 |
| container with `OOMORI_MEMORY_LIMIT`, both kernels | 0 of 40 | 0 of 40 |
| two processes, 6.8: kill-rate report or first run; second run | 0 of 20; 1 of 20 | 0 of 20; 2 of 20 |
| two processes, 5.4: kill-rate report or first run; second run | 12 of 20; 12 of 20 | 6 of 20; 7 of 20 |

The burst was admitted at 158 and 319 to 326 MiB/s under the prototype, against 193 and 385 under the current rule.

### Two processes, each with its own share of `GOMEMLIMIT`

| Kernel | Current: kills, both together MiB/s | Prototype: kills, both together MiB/s |
|---|---|---|
| 6.8 | 0 of 20, 78 | 0 of 20, 138 |
| 5.4 | 0 of 20, 78 | 0 of 20, 145 |

With the default margin and no `GOMEMLIMIT`, the same pair was killed in 1 to 12 of 20 runs.
Fewer admissions do not explain it:
on 5.4 the prototype let the pair through at 142 MiB/s without shares, killing 7 of 20,
and at 145 MiB/s with them, killing none.
In every run with shares, each probe's guard named the Go runtime as its tightest term.
Each guard's Go runtime layer counts only its own process, so neither can admit past its share whatever the other does;
the two shares, 80% of the limit, leave the rest for memory the Go runtime does not count.
The margin of 5% is of the limit, not of the share:
with the default of 20%, each process could admit at most 20% of the limit.

## Conclusion

1. Under the current rule no pair of the sweep passes the gate on false rejections:
   60% to 90% of the fitting burst is rejected without need.
   Under the prototype, `GOMEMLIMIT` at 80% or 85% with a margin of 10% or 15%, 85% with 20% and 75% with 10%,
   pass both gates on both kernels.
2. Under the current rule the steady load fails both gates; under the prototype it passes both with a margin of 20%.
   A margin of 50% fails the gate under either rule, so the metric can fail.
3. Setting `GOMEMLIMIT` while a burst runs does not let it through.
4. Memory released before it was written is over-admitted in full where the cgroup is the tighter term,
   and not where `GOMEMLIMIT` is; writing it before the release closes the gap.
5. `memory.pressure` gave no warning before the kill of anonymous memory without swap; it is not a signal to reject on.
6. The prototype removes most false rejections, keeps every gate on kills,
   and costs about 18% of the throughput of a burst that does not fit and two kills in 100 bursts on 5.4.
   The choice of rule is the owner's.
7. Two processes with their own shares of `GOMEMLIMIT` and a small margin were never killed,
   under either rule, on either kernel;
   with the default margin and no shares they were killed in up to 12 of 20 runs.
   A static split costs a busy process the share of an idle one.

## Limits

- 10 runs for each pair of the sweep and each steady load, 20 for the other parts, 50 for the burst.
- The sweep did not try 90%, the ratio the README uses as its example.
- Why the prototype admits a burst more slowly, and why two of its bursts on 5.4 were killed, was not looked at.
- The shares were tried with two processes, equal shares of 40% and a margin of 5% only.
- Pressure was read on one workload, anonymous memory without swap;
  a load with page cache or swap may stall before a kill.
