# 014 — Calls that help, and the bound in flight, with three and ten processes

- Status: done

## Goal

Measure what the guards' calls to return memory cost when every call helps,
in the stress test of the design envelope,
and whether the bound on what a process has in flight holds with more than two processes.
The first is open question 19 of the [design](../design.md#open-questions):
the gap between two calls grows only while they do not help,
and two processes refused at the margin called 4 to 5 times a second each
([plan 013](013-large-requests-from-several-processes.md)).
The second was measured with two processes only.

## Scope

In scope:

- Processes that reserve and are refused at the margin,
  3 in the normal case of the design envelope and 10 in the stress test,
  in 1 GiB with the default margin, 205 MiB, and `GOMEMLIMIT` at 90% of the limit.
- The load.
  Each process keeps a live heap as a list of nodes of 64 bytes.
  Each of its callers reserves a buffer of between half the largest size and all of it,
  writes it, holds it for one interval and drops it;
  a refused request is asked again 10 ms later, and nothing else paces the callers.
  What the processes drop fills the room until the margin refuses them, and a guard's call returns it,
  so no other process is needed to hold them at the margin.
- For each number of processes, what the others can admit in one interval within the bound,
  the margin divided by the other processes, and above it:

  | Cell | Processes | CPU limit | Interval | Live heap of each | Callers × largest request | The others in one interval | Share of the margin |
  |---|---|---|---|---|---|---|---|
  | within | 3 | one processor | 100 ms | 160 MiB | 2 × 32 MiB | 128 MiB | 0.63 |
  | above | 3 | one processor | 100 ms | 160 MiB | 8 × 32 MiB | 512 MiB | 2.5 |
  | within | 10 | 300 millicores | 500 ms | 48 MiB | 1 × 14 MiB | 126 MiB | 0.62 |
  | above | 10 | 300 millicores | 500 ms | 48 MiB | 2 × 28 MiB | 504 MiB | 2.5 |

- The control for the cost.
  The guard shapes this load, so the same processes without one do not do the same work in 1 GiB: they are killed.
  The control is the same processes without a guard in 2 GiB, each paced to what a guarded process was admitted:
  the same volume allocated, collected by the runtime alone.
  The cost is the processor time of the scope with guards less that of the control,
  the control's scaled by the volume when the two differ.
- Beside it, not judged: the same volume without a guard in 1 GiB,
  each process under a `GOMEMLIMIT` of its share of 80% of the limit, 273 MiB of 3 and 82 MiB of 10.
  It says what living in that memory costs when the runtime does the collecting.
- Beside it, not judged: the ten processes asking at a quarter of what they were admitted flat out, and their control.

The aims of the [specification](../spec.md) are stated for heaps that are all live.
They are applied here to processes that allocate as fast as the guards admit, at the margin,
which is the most calls the rule for the gap allows; the verdict is read there.

Out of scope:

- A cap on calls that help; if the aims are not met, a plan of its own measures one.
- Coordination among processes.
- Live heaps of bytes, which a collection does not walk.

Depends on [012-what-a-sample-allocates.md](012-what-a-sample-allocates.md)
and [013-large-requests-from-several-processes.md](013-large-requests-from-several-processes.md).

## Steps

- [x] The load, the cells and the control, chosen and written down above.
      The probe's workload `burst` keeps a live heap; the cells are `herd`, `herdabove` and `herdpaced` of the guest script.
- [x] A calibration: each cell once for 60 s on each kernel, with the admissions traced,
      to set the pace of the controls and to check that a cell is refused and that "above" is above.
- [x] Predictions, written before the runs.
- [x] `herd`: the cells within the bound, 20 runs of 180 s on each kernel;
      the first 5 runs of each alternate with the control and with the processes under their shares.
- [x] `herdabove`, 5 runs, and `herdpaced`, 3 runs and 3 of its control.
- [x] The host's load logged beside every run.
- [x] The report, and the design brought up to date.

## Calibration

One run of 60 s of each cell, on 5.4 and on 6.8; none of it is a result.

- Within the bound no run was killed, and every process was refused 2 700 to 10 000 times and admitted 25 to 200.
  A guard called 31 to 38 times with 3 processes and 6 to 27 times with 10, and 9 calls in 10 helped.
- Above the bound every run was killed, on 6.8 within 1 s.
- Summed over all processes in windows of one interval of the wall clock, on 6.8:
  within the bound at most 169 MiB with 3 processes and 109 MiB with 10, under the margin;
  above it 338 MiB and 323 MiB.
- A guarded process was admitted 67 to 82 MiB a second with 3 processes and 5.4 to 8.0 with 10.
  The controls are paced at 71 MiB a second on 5.4 and 75 on 6.8, and at 8.0 and 6.0.
- The scope with guards took 2 100 to 2 700 ms of processor time in 10 s with 3 processes, the control 1 000 to 1 200;
  with 10, 1 000 to 1 400 against 320 to 470.
  Under their shares the processes took 2 700 to 3 000 ms, and 1 300 to 1 700.

## Predictions

Written after the calibration and before the runs.

- **Kills within the bound.**
  None in 20 runs, for 3 and for 10 processes, on both kernels.
  The rule of the design holds for more than two processes:
  what the others admit in an interval stays under the margin.
- **Kills above the bound.**
  At least 4 of 5 runs, for 3 and for 10 processes, on both kernels.
- **The case of open question 19.**
  Every process is refused in every run within the bound,
  at least 9 calls in 10 help, and a guard calls about once in 2 s with 3 processes and once in 3 to 8 s with 10:
  the gap of 20 times a call, not the interval, sets the pace.
- **Cost.**
  Over the aims in both cases:
  9% to 16% of the CPU limit with 3 processes, where the aim is 2%, and 20% to 32% with 10, where it is 5%.
  The costliest 10 s is over its aim as well.
- **Under their shares** the processes take at least as much processor time as with guards, for the same volume.
  If so, most of what the guards cost here is the price of living in 1 GiB,
  which a cap on the calls cannot take away without admitting less.
- **Paced at a quarter**, the ten processes are refused in less than a tenth of their requests,
  and the guards cost 3% to 7% of the CPU limit.

## Verification

Read by the owner's rule of 2026-12-03, in the [specification](../spec.md):

- The guards' processor time as a share of the CPU limit is at most 5% over the run in the stress test
  and 2% in the normal case,
  and the costliest 10 s no more than the aim above the costliest 10 s of the control:
  open question 19 is settled as accepted.
  Above either aim, a plan of its own measures a cap.
  The verdict is read in the cells within the bound, flat out.
- A cell within the bound counts for the cost only where every process was refused and at least 9 calls in 10 helped.
- The kills within the bound and above it are reported for each number of processes.
  No kill in 20 runs shows a rate under 14%, at 95%.
  The cells above the bound are the control:
  unless at least 4 of 5 runs are killed there, the cells within it show nothing.
- A run in which the host's load took the guest's processors, read from the steal time,
  is marked and left out of the cost.

## Outcome

Measured as planned; the [report](../research/2026-12-04-calls-that-help-under-stress.md) has the figures.

- **Open question 19 stays open: the aim is not met.**
  With 3 processes, every call helping, the guards cost 12.8% to 17.3% of the CPU limit against an aim of 2%.
  By the owner's rule a plan of its own measures a cap; it is not yet written.
- The cells with 10 processes do not count for the cost by the rule above:
  0.79 to 0.92 of the calls of a run helped, under 9 in 10 in 39 of 40 runs.
  As measured they cost 21.9% to 29.7% against an aim of 5%.
- The bound held with 3 and with 10 processes: no kill in 20 runs of each on either kernel, every process refused.
- Above the bound 17 of 20 runs were killed, which meets the control's condition,
  but 16 of them at the start, when every process admits against an empty container.
  Past the start 1 of 4 runs was killed, at the end of a pause of 63 s, as in plan 013;
  the three others outlived pauses of 32 s and more.
- Predictions that were wrong: 9 calls in 10 helping with 10 processes;
  the pace of the calls with 10 processes on 5.4, as often as once in 1.9 s;
  one pair with 3 processes on 6.8 cost 17.3%, above the 16% predicted.
- Not planned and done: the threshold for steal time, 100 ms in 10 s, was chosen after the runs; no run reached it.
- The design and the README carry the result.
