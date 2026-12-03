# What the guards' calls cost at the margin, with 3 and 10 processes

- Date: 2026-12-03, written up 2026-12-04
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library of `75fe8b6`; the probe and the cells of the tag `exp/2026-12-03-herd`

## Question

[Plan 014](../plans/014-calls-that-help-under-stress.md) asks two things.

The gap between a guard's calls to return memory grows only while the calls do not help
(open question 19 of the [design](../design.md#open-questions)).
What do the calls cost where every one helps, with the 3 processes of the normal case of the design envelope
and the 10 of its stress test, against the aims of the [specification](../spec.md):
2% of the CPU limit in the normal case and 5% in the stress test, over the run and in the costliest 10 s?

The bound on what a process may have in flight was measured with two processes
([report](2026-12-03-large-requests-from-several-processes.md)).
Does it hold with 3 and with 10: no kill where the others can admit less than the margin in one interval?

## Method

`kerneltest/guest/vm.sh oom` on each guest, parts `herd`, `herdabove` and `herdpaced`;
each run is the probe and its spawned copies in a new transient systemd scope, for 180 s.
The memory limit is 1 GiB, the margin the default of 20%, 205 MiB, and `GOMEMLIMIT` 90% of the limit in every process.

Each process keeps a live heap as a list of nodes of 64 bytes.
Each of its callers reserves a buffer of between half the largest size and all of it with `TryReserve`,
writes it, holds it for one interval and drops it;
a refused request is asked again 10 ms later, and nothing else paces the callers.
What the processes drop fills the room until the margin refuses them, and a guard's call returns it.

| Cell | Processes | CPU limit | Interval | Live heap of each | Callers × largest request | The others in one interval | Share of the margin |
|---|---|---|---|---|---|---|---|
| within | 3 | one processor | 100 ms | 160 MiB | 2 × 32 MiB | 128 MiB | 0.63 |
| above | 3 | one processor | 100 ms | 160 MiB | 8 × 32 MiB | 512 MiB | 2.5 |
| within | 10 | 300 millicores | 500 ms | 48 MiB | 1 × 14 MiB | 126 MiB | 0.62 |
| above | 10 | 300 millicores | 500 ms | 48 MiB | 2 × 28 MiB | 504 MiB | 2.5 |

- **within**: 20 runs on each kernel.
- **above**: 5 runs on each kernel.
- **control**, beside the first 5 runs within: the same processes without a guard in 2 GiB,
  each paced to what a guarded process had been admitted in the calibration.
  The guard shapes the load, so the same processes without one in 1 GiB are killed and are no control.
- **shares**, beside the same 5 runs, not judged: the control's processes in 1 GiB,
  each under a `GOMEMLIMIT` of its share of 80% of the limit, 273 MiB of 3 and 82 MiB of 10.
- **paced**, not judged: the ten processes with guards asking at a quarter of the control's pace,
  3 runs, and 3 of their control at the same pace.

The cost of the guards is the processor time of the scope with guards less that of the control of the same number,
the control's scaled by the volume allocated where the two differ,
as a share of the CPU limit: of 10 000 ms in 10 s with 3 processes and of 3 000 ms with 10.
Processor time is read from the scope in windows of 10 s; the first window is left out.
The costliest 10 s is the largest window of a run less the largest of its control.

The plan was written with its predictions before the runs.
By its rule a cell within the bound counts for the cost only where every process was refused
and at least 9 calls in 10 helped.

The host's load was logged every 10 s and the guest's steal time read in every window.
A run would be marked where a window had more than 100 ms of steal, 1% of a processor;
that threshold was chosen after the runs.

## Result

### Kills

| Cell | Processes | 5.4 | 6.8 |
|---|---|---|---|
| within | 3 | 0 of 20 | 0 of 20 |
| within | 10 | 0 of 20 | 0 of 20 |
| above | 3 | 4 of 5 | 4 of 5 |
| above | 10 | 4 of 5 | 5 of 5 |

Within the bound every process of every run was refused:
26 754 to 30 307 times in a run with 3 processes, 6 769 to 13 620 with 10.
No sample was stale and every guard ended healthy.

Above the bound the kills came at the start in nearly every run.
In 16 of the 17 killed runs the first kill came within 3 s,
on 6.8 before any process had reported a refusal:
every process starts with the container empty and admits all its callers against the same room.
The runs in which every process was still alive after the start:

| Run | What followed in 180 s |
|---|---|
| 5.4, 3 processes | not killed; refused 134 422 times or more each; 32 s at the longest without an admission in a process |
| 5.4, 10 processes | not killed; one process was admitted nothing for 177 s |
| 6.8, 3 processes | not killed; refused 132 990 times or more each; 41 s at the longest without an admission |
| 6.8, 10 processes | killed after 64 s, a process having gone 63 s without an admission |

On 5.4 a run goes on with the processes that are left after a kill, and on 6.8 the kill ends the run,
so what follows a first kill is seen on 5.4 alone:
of the four runs with 3 processes that lost one at the start, two lost a second, after 43 s and after 63 s,
with no more than 8 s and 6 s without an admission in a process;
the runs of 10 that lost one at the start had 44 to 68 s without an admission in a process and no second kill.

### What the guards did within the bound

| | 3 processes, 5.4 | 3 processes, 6.8 | 10 processes, 5.4 | 10 processes, 6.8 |
|---|---|---|---|---|
| Calls in a process, 180 s | 94 to 118 | 101 to 129 | 32 to 94 | 25 to 67 |
| One call in a process every | 1.5 to 1.9 s | 1.4 to 1.8 s | 1.9 to 5.6 s | 2.7 to 7.2 s |
| Calls that helped, of a run | 0.98 to 1.00 | 0.99 to 1.00 | 0.86 to 0.90 | 0.79 to 0.92 |
| The same, lowest in a process | 0.97 | 0.98 | 0.72 | 0.64 |
| Volume, all processes | 203 to 250 MiB/s | 219 to 306 MiB/s | 70 to 96 MiB/s | 45 to 73 MiB/s |

Every call forced a collection:
the forced collections of a process equal its calls in 518 of the 520 processes of the 80 runs, and differ by one in 2.

With 10 processes fewer than 9 calls in 10 helped in 39 of the 40 runs,
and in each of the 10 that have a control.
By the plan's rule the cells with 10 processes do not count for the cost; they are given below as measured.

### Cost

The 5 pairs of each cell; processor time of the scope in ms for each 10 s, the mean over the run.

| | 3 processes, 5.4 | 3 processes, 6.8 | 10 processes, 5.4 | 10 processes, 6.8 |
|---|---|---|---|---|
| With guards | 2 318 to 2 564 | 2 499 to 3 204 | 1 355 to 1 443 | 974 to 1 225 |
| Control, 2 GiB | 996 to 1 070 | 1 076 to 1 124 | 476 to 553 | 386 to 425 |
| Under shares, 1 GiB | 2 822 to 2 899 | 3 035 to 3 085 | 1 541 to 1 600 | 1 309 to 1 362 |
| Volume with guards | 203 to 231 MiB/s | 228 to 306 MiB/s | 82 to 88 MiB/s | 45 to 73 MiB/s |
| Volume of the control and of the shares | 213 MiB/s | 225 MiB/s | 80 MiB/s | 60 MiB/s |
| **Guards less control, of the CPU limit** | **12.8% to 14.9%** | **13.7% to 17.3%** | 27.7% to 29.7% | 21.9% to 24.8% |
| The mean of the 5 | 14.0% | 15.0% | 28.6% | 23.4% |
| The costliest 10 s, less the control's | 16.5% to 21.8% | 18.8% to 22.2% | 32.2% to 37.6% | 22.4% to 35.6% |
| The aim | 2% | 2% | 5% | 5% |
| Counts by the plan's rule | yes | yes | no | no |
| System time of it, of the CPU limit | 2.9% to 3.4% | 4.2% to 4.6% | 4.2% to 5.9% | 6.3% to 7.5% |
| The cost divided by the calls | 76 to 88 ms | 76 to 82 ms | 25 to 29 ms | 28 to 38 ms |
| Collections: with guards, forced among them | 466 to 527, 300 to 331 | 503 to 726, 316 to 382 | 647 to 714, 527 to 592 | 384 to 576, 309 to 455 |
| Collections: control | 235 to 237 | 247 to 253 | 339 to 346 | 266 to 270 |
| Collections: under shares | 787 to 807 | 839 to 853 | 986 to 1 038 | 799 to 832 |
| Shares less control, of the CPU limit | 17.2% to 20.6% | 20.0% to 27.1% | 36.2% to 39.2% | 22.8% to 39.1% |

The processes with guards took less processor time than the same processes under their shares in all 20 pairs,
by 0.9% to 14.2% of the CPU limit for the same volume.
None of the runs under shares was killed.

Paced at a quarter, the ten processes were refused in 1 of 1 038 requests on 5.4 and in 9 of 792 on 6.8.
Their guards called 84 to 110 times in a run, all processes together, 94% to 100% of the calls helping,
and cost 5.0% to 5.9% of the CPU limit on 5.4 and 3.6% to 4.9% on 6.8;
the costliest 10 s was 5.3% to 7.1% and 1.9% to 9.6% above the control's.

### The host

The load of the host, of 32 processors, was 1.1 to 4.2 over the runs, with no CPU pressure recorded.
The steal time was 0 or 10 ms in every window of 10 s but two, which had 20 ms.
No run was marked.

## The predictions

| Prediction | Outcome |
|---|---|
| No kill in 20 runs within the bound, 3 and 10 processes, both kernels | held |
| At least 4 of 5 killed above it | held; nearly all at the start |
| Every process refused in every run within | held |
| At least 9 calls in 10 help | held with 3 processes; **wrong with 10**: 0.79 to 0.92 of a run |
| A call about once in 2 s with 3 processes, once in 3 to 8 s with 10 | held with 3; with 10 as often as once in 1.9 s on 5.4 |
| Cost of 9% to 16% with 3 processes, 20% to 32% with 10 | one pair of 3 on 6.8 at 17.3%; the rest within |
| The costliest 10 s over its aim as well | held |
| Under shares at least as much processor time as with guards | held in all 20 pairs |
| Paced at a quarter: refused in under a tenth of the requests, 3% to 7% | held |

## Conclusion

- **Open question 19: the aim is not met.**
  With 3 processes at the margin, every call helping,
  the guards cost 12.8% to 17.3% of the CPU limit against an aim of 2%,
  and the costliest 10 s is 16.5% to 22.2% above the control's.
  By the owner's rule of 2026-12-03 a plan of its own measures a cap.
- With 10 processes on 300 millicores the guards cost 21.9% to 29.7% against an aim of 5%.
  That does not count by the plan's rule, because 8% to 21% of the calls of a run did not help;
  it is over the aim by more than that share.
- The cost goes with the calls.
  Each one forces a collection;
  the cost divided by the calls is 76 to 88 ms of processor time with a live heap of 160 MiB of nodes
  and 25 to 38 ms with one of 48 MiB, the refusals and what is written again after a call included.
  A sixth to a third of the cost is system time.
- With 3 processes a call came every 1.4 to 1.9 s in a process.
  A reading, not a result:
  that is about 20 times the cost of a call, which is the rule for the gap;
  the rule bounds each guard to about a twentieth of one processor,
  and the aim is stated for the container, against its CPU limit,
  so the cost grows with the number of processes and with a smaller limit.
- The same volume in the same memory without a guard, under shares, took more processor time, not less.
  A reading, not a result:
  most of what the guards cost here is what it costs to run at the edge of 1 GiB,
  and a cap on the calls would not take that away without the processes being admitted less.
  No cap was run.
- At a quarter of the pace, where next to nothing is refused, the guards of the ten processes cost 3.6% to 5.9%:
  about the aim of the stress test.
- **The bound held with 3 and with 10 processes.**
  With 0.62 to 0.63 of the margin for the others to admit in an interval,
  no run of 80 was killed, each process refused thousands of times.
  None in 20 shows a rate under 14% in a cell, at 95%.
- With 2.5 times the margin the processes were killed in 17 of 20 runs, 16 of them as they started together.
  Past the start, 1 of 4 runs was killed in 180 s, and 2 of 4 that had lost a process.
  The processes paused as the pair of the earlier report did, for 32 to 68 s in a process:
  the one run killed past the start had gone 63 s without an admission and was killed at 64 s,
  and the three others outlived their pauses.
  The second kills on 5.4 came without a pause.

## Limits

- One run length, one size of container, one hold time, and one live heap for each number of processes.
- The verdict is read with the processes allocating as fast as the guards admit, at the margin.
  The aims of the specification are stated for heaps that are all live.
- The control is paced to the volume of the calibration, and its processor time is scaled by the volume,
  up to 1.36 times in one pair; the scaling assumes that processor time follows the volume.
- The control has twice the memory.
  What the guards cost against a process that lives in 1 GiB by other means is the comparison with the shares,
  which was not judged.
- The cells above the bound start every process at once in an empty container; a later start was not run,
  so a rate of kills past the start is not known for more than two processes.
- On 6.8 a kill ends the run; what follows a first kill is seen on 5.4 alone.
- Why a tenth to a fifth of the calls did not help with 10 processes was not traced.
- A refused request is asked again every 10 ms; the processor time of the refusals is in the cost.
- The threshold for steal time was chosen after the runs.
- Live heaps of bytes, which a collection does not walk, were not run.
