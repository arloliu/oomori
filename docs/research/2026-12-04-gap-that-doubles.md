# A gap between the guard's own calls that doubles while the room stays short

- Date: 2026-12-04
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library of `28fdeba`, the tag `exp/2026-12-04-gap`, a variant built only to be measured;
  the probe and the cells of `de44661`

## Question

[Plan 017](../plans/017-gap-that-doubles-while-the-room-stays-short.md) measures a cap for open question 19 of the [design](../design.md#open-questions).

The gap between a guard's calls to return memory grows only while the calls do not help.
Processes held at the margin, whose calls help every time, call at the least gap,
and their guards cost 12.8% to 17.3% of the CPU limit where the aim of the [specification](../spec.md) is 2%,
and 21.9% to 29.7% where it is 5% ([report](2026-12-04-calls-that-help-under-stress.md)).

In the variant the gap doubles after each call the guard makes on its own while the room stays short,
helped or not, up to a ceiling of 30 s or of 60 s.
What do the guards then cost against the aims, what does the variant take away,
and does anything that rested on a prompt call get worse?

## Method

`kerneltest/guest/vm.sh oom` on each guest;
each run is the probe and its spawned copies in a new transient systemd scope.
`GOMEMLIMIT` is 90% of the memory limit in every process, and the margin the default of 20%.

**The rule as built.**
The gap of the guard's own calls is kept beside today's gap,
and a call of the guard's own waits for the longer of the two.
It doubles after each call the guard made for its estimate of the garbage or for the first waiter in line,
from 20 times the call or one interval, up to the ceiling.
It returns to nothing once no sample has been short for as long as the gap is:
short of the estimated garbage, or with a waiter that has waited two samples.
The net's call is not under it and does not double it, and neither does a call that `Reclaim` asked for.
The ceiling is read from an environment variable; without it the rule is off.
So today's build, in every run below, is the variant's binary with the rule off.

**The cost**, the cell `herdgap`: the cells within the bound of the report above, in runs of 300 s.

| Processes | CPU limit | Memory limit | Interval | Live heap of each | Callers × largest request | Ceilings |
|---|---|---|---|---|---|---|
| 3 | one processor | 1 GiB | 100 ms | 160 MiB of nodes | 2 × 32 MiB | none, 30 s |
| 10 | 300 millicores | 1 GiB | 500 ms | 48 MiB of nodes | 1 × 14 MiB | none, 30 s, 60 s |

Each caller reserves a buffer with `TryReserve`, writes it, holds it one interval and drops it;
a refused request is asked again 10 ms later.
Each guarded run is followed by two controls, the same processes without a guard in 2 GiB,
both paced to what the processes of that run wrote:

- **the control**, paced by one sleep; the plan's verdict is on it;
- **the control that waits**, paced by sleeps of 10 ms, as often as a refused caller wakes to ask again;
  it counts its waits.

A guarded run and its two controls are a pair.
With 3 processes there are 3 pairs of each build on each kernel, and with 10 processes 2 pairs:
fewer than the 6 and 4 the plan first had, by the owner's choice of 2026-12-04, for the time they take.
The builds alternate.

The cost of the guards is the processor time of the scope with guards less that of the control,
the control's scaled by the volume written,
as a share of the CPU limit: of 10 000 ms in 10 s with 3 processes and of 3 000 ms with 10.
Processor time is read from the scope in windows of 10 s; the first window is left out.
The costliest 10 s is the largest window of a run less the largest of its control.

**The loop of a refused caller**, a second reading, by a formula fixed in the plan before the runs.
The processor time of one wait is what the control that waits took more than the control,
both scaled to the volume of the guarded run, over the waits it counted.
The loop in a guarded run is that time for each of its refusals, and the cost net of the loop is the cost less it.
The costliest 10 s is also read against the costliest of the control that waits.
The cell `herdidle`, once on each kernel, gives the time of a wait a second way:
the processes with no guard, which allocate nothing and wait 10 ms where a refused caller would.

A pair counts where no process was killed and the guest had under 100 ms of steal time in every 10 s.
The host's load was logged every 10 s.

**What must not get worse**, each cell once on each kernel;
2 runs were planned, and the owner chose one on 2026-12-04, once the cost on 6.8 was in.
The cells of this plan run on today's build and on the variant.
Each is one process in 512 MiB under one processor, with 160 MiB live and an interval of 100 ms.

- `gapwaiters`: the process asks for 150 MiB at a time with a `Reserve` that waits.
  Two such buffers do not fit, so each request after the first two waits until a call has collected the buffer before.
  It asks for 120 s, asks nothing for 200 s, and asks again for 60 s.
  Ceilings: none, 30 s, 60 s.
- `gapbursts`: 2 callers reserve up to 32 MiB as in `herdgap` for 100 s, are quiet for 15 s or for 90 s,
  and ask again for 60 s.
  Ceilings: none, 30 s.
- `gapdrop`: after the same 100 s the process drops its 160 MiB and asks for 300 MiB,
  which fits only once they are collected, with `TryReserve` every 10 ms or with a `Reserve` that waits.
  It does not call `Reclaim`.
  Ceilings: none, 30 s.

The cells of earlier plans run once on the variant under a ceiling of 30 s, and are read against their reports:
`drop` of plan 011, `droplate` of plan 016, `reclaim` of plan 009 and `cliff` of plan 015.
Today's build was not run in them again.

The plan was written with its predictions after a calibration and before the runs.

## Result

No process was killed in any run.
Every pair counted: the most steal time in 10 s was 10 ms on both kernels.

### Cost against the control

Each range is over the pairs of a cell, and the mean is in parentheses.

| Kernel | Processes | Ceiling | Pairs | Cost, % of the limit | From 120 s on | Costliest 10 s | Aim |
|---|---|---|---|---|---|---|---|
| 6.8 | 3 | none | 3 | 15.3 to 18.1 (16.6) | 16.2 | +19.0 to +21.2 | 2 |
| 6.8 | 3 | 30 s | 3 | 4.4 to 4.7 (4.5) | 4.8 | +3.8 to +6.4 | 2 |
| 6.8 | 10 | none | 2 | 23.0 to 23.1 (23.0) | 23.3 | +30.0 to +31.3 | 5 |
| 6.8 | 10 | 30 s | 2 | 17.0 to 17.5 (17.2) | 17.3 | +18.6 to +18.7 | 5 |
| 6.8 | 10 | 60 s | 2 | 17.1 to 17.5 (17.3) | 17.8 | +19.8 to +22.8 | 5 |
| 5.4 | 3 | none | 3 | 13.6 to 14.5 (14.1) | 14.1 | +18.1 to +20.7 | 2 |
| 5.4 | 3 | 30 s | 3 | 5.0 to 5.5 (5.2) | 5.4 | +6.8 to +7.6 | 2 |
| 5.4 | 10 | none | 2 | 29.4 to 30.5 (30.0) | 30.3 | +32.3 to +38.2 | 5 |
| 5.4 | 10 | 30 s | 2 | 20.0 to 21.8 (20.9) | 21.6 | +23.3 to +24.2 | 5 |
| 5.4 | 10 | 60 s | 2 | 21.3 to 21.7 (21.5) | 21.8 | +26.1 to +29.1 | 5 |

Every cell is over its aim, over the run and in the costliest 10 s, and the two ceilings are not told apart.

### Net of the loop of a refused caller

| Kernel | Processes | Ceiling | A wait, µs | The loop, % | Net, % of the limit | Costliest 10 s against the control that waits | Aim |
|---|---|---|---|---|---|---|---|
| 6.8 | 3 | none | 10 to 29 | 0.4 to 1.4 | 14.0 to 17.7 (15.6) | +17.7 to +19.1 | 2 |
| 6.8 | 3 | 30 s | 40 to 48 | 2.3 to 2.8 | 1.7 to 2.2 (2.0) | +1.9 to +3.7 | 2 |
| 6.8 | 10 | none | 44 to 45 | 8.7 | 14.3 | +19.3 to +22.8 | 5 |
| 6.8 | 10 | 30 s | 43 to 49 | 12.8 to 14.4 | 2.5 to 4.6 (3.6) | +3.5 to +5.7 | 5 |
| 6.8 | 10 | 60 s | 45 to 48 | 13.8 to 14.7 | 2.8 to 3.3 (3.0) | +5.4 to +8.1 | 5 |
| 5.4 | 3 | none | 36 to 58 | 1.7 to 2.8 | 11.7 to 11.8 (11.8) | +15.1 to +16.7 | 2 |
| 5.4 | 3 | 30 s | 62 to 75 | 3.6 to 4.3 | 0.7 to 1.9 (1.4) | +2.9 to +3.2 | 2 |
| 5.4 | 10 | none | 59 to 60 | 8.9 to 10.2 | 19.3 to 21.6 (20.4) | +23.7 | 5 |
| 5.4 | 10 | 30 s | 60 to 61 | 17.3 to 17.9 | 2.7 to 3.9 (3.3) | +5.3 to +6.8 | 5 |
| 5.4 | 10 | 60 s | 58 | 17.7 to 17.9 | 3.6 to 3.9 (3.7) | +7.7 to +8.8 | 5 |

- Under a ceiling the processes are refused for nearly all of a run,
  and the loop is more than half of what the guards cost against the control:
  2.3% to 4.3% of the limit with 3 processes and 12.8% to 17.9% with 10.
- Net of it, under a ceiling of 30 s, the guards are at the aim with 3 processes on 6.8, 1.7% to 2.2%,
  and under it on 5.4; with 10 processes they are under the aim on both kernels.
  Today's build is 6 to 8 times over the aim with 3 processes and 3 to 4 times with 10.
- A ceiling of 60 s is not below 30 s: 3.0% against 3.6% on 6.8, and 3.7% against 3.3% on 5.4.
- The costliest 10 s is over the aim against the control that waits as well:
  under 30 s in 5 of 6 pairs with 3 processes and 3 of 4 with 10, and in every pair under 60 s.
  The calls of a run come close together at its start, while the gap is still short.
- The control that waits counted 1.3% to 3.4% more waits than the guarded run had refusals under a ceiling,
  and 5% to 20% more beside today's build.
  A wait beside today's build with 3 processes on 6.8 took 10 to 29 µs,
  against 40 to 48 µs in the other cells of that kernel:
  the control that waits is a poor match for a guarded run that writes at a high rate,
  and the net cost of today's build on 6.8 is the less sure for it.
- `herdidle` gave 356 and 464 ms of processor time in 10 s with 3 and 10 processes on 6.8, and 438 and 614 ms on 5.4.
  By its time for a wait the net cost under 30 s is 0.9% to 1.2% and 3.0% to 3.6% on 6.8,
  and 0.7% to 1.2% and 1.9% to 3.5% on 5.4: lower than by the control that waits, and it allocates nothing.

### What the guards did, and what the variant takes away

| Kernel | Processes | Ceiling | Calls by a process | Share that helped | Refusals of a process | MiB written (mean) | Share of today's | Longest without an admission |
|---|---|---|---|---|---|---|---|---|
| 6.8 | 3 | none | 187 to 209 | 1.00 | 44,698 to 46,414 | 86,255 | | 1.6 to 4.2 s |
| 6.8 | 3 | 30 s | 12 to 13 | 0.92 to 1.00 | 57,168 to 57,450 | 5,893 | 6.8% | 15.8 to 26.4 s |
| 6.8 | 10 | none | 51 to 95 | 0.78 to 0.93 | 15,001 to 21,020 | 20,536 | | 7.8 to 20.9 s |
| 6.8 | 10 | 30 s | 10 to 44 | 0.77 to 1.00 | 25,819 to 27,243 | 5,710 | 27.8% | 11.0 to 29.4 s |
| 6.8 | 10 | 60 s | 7 to 18 | 0.72 to 1.00 | 27,469 to 28,169 | 3,217 | 15.7% | 22.1 to 59.6 s |
| 5.4 | 3 | none | 161 to 188 | 0.99 to 1.00 | 47,501 to 50,283 | 64,707 | | 2.8 to 4.3 s |
| 5.4 | 3 | 30 s | 13 to 14 | 1.00 | 57,159 to 57,610 | 5,992 | 9.3% | 13.4 to 28.9 s |
| 5.4 | 10 | none | 70 to 154 | 0.81 to 0.95 | 10,964 to 16,458 | 26,674 | | 7.0 to 11.1 s |
| 5.4 | 10 | 30 s | 10 to 32 | 0.81 to 1.00 | 25,539 to 27,601 | 6,094 | 22.8% | 12.0 to 29.1 s |
| 5.4 | 10 | 60 s | 7 to 24 | 0.72 to 1.00 | 27,217 to 28,021 | 3,354 | 12.6% | 34.7 to 60.0 s |

At the margin a process is admitted what a call returns, so what it writes falls with the calls:
under a ceiling of 30 s, to 7% to 9% of what today's build admits with 3 processes and 23% to 28% with 10.
A process then goes up to one ceiling without an admission.

### Waiters that follow one another

How long each request waited, in seconds, in the order they were asked.
The first two requests of a run and after the quiet time fit and are left out.

| Kernel | Ceiling | Before the quiet time | After it |
|---|---|---|---|
| 6.8 | none | 70 waiters, 1.4 to 1.9 each | 35 waiters, 1.4 to 1.8 each |
| 6.8 | 30 s | 1.4, 2.6, 5.2, 10.2, 20.2, 30.1, 30.1, 30.1 | 1.7, 3.4, 6.6, 13.0, 26.0 |
| 6.8 | 60 s | 1.5, 2.8, 5.4, 10.7, 21.5, 31.9, 42.9, 60.1 | 2.3, 4.5, 8.9, 17.7 |
| 5.4 | none | 68 waiters: the first 5.2, the others 1.3 to 1.9 | 33 waiters: the first 3.7, the others 1.7 to 2.0 |
| 5.4 | 30 s | 5.1, 5.0, 9.9, 19.7, 30.1, 30.1, 30.1 | 1.6, 3.1, 6.0, 12.0, 23.8 |
| 5.4 | 60 s | 2.1, 4.0, 7.8, 15.5, 30.9, 60.1 | 1.7, 3.3, 6.5, 12.9, 25.6 |

- No waiter waited longer than the ceiling and a call: 30.1 s and 60.1 s.
- The first waiter after a time with room waited as long as on today's build or less, within 1 s:
  1.4 to 1.5 s against 1.4 s on 6.8, and 5.1 s and 2.1 s against 5.2 s on 5.4.
- After the quiet time of 200 s the gap had returned on every build.
- On 6.8 under 60 s the waiter of 31.9 s was returned before the gap was over:
  by a call of the net, which is not under the gap, as read from the timing.

### Two bursts

| Kernel | Ceiling | Quiet | Calls in the first burst | First call of the second burst | Then |
|---|---|---|---|---|---|
| 6.8 | none | 15 s | 59, 1.5 to 1.8 s apart | 0.3 s into it | every 1.7 to 2.9 s |
| 6.8 | 30 s | 15 s | 8, the last 30.1 s apart | 14.2 s into it | 30.1 s later |
| 6.8 | none | 90 s | 58 | 0.2 s into it | 30.1 s later, then every 1.7 to 1.8 s |
| 6.8 | 30 s | 90 s | 8 | 0.2 s into it | 30.1 s later, then after 1.8, 3.4, 6.7, 13.2 s |
| 5.4 | none | 15 s | 57, 1.7 s apart | 0.2 s into it | every 1.7 s |
| 5.4 | 30 s | 15 s | 8, the last 30.1 s apart | 14.9 s into it | 30.1 s later |
| 5.4 | none | 90 s | 59 | 0.2 s into it | 30.1 s later, then every 1.7 to 1.8 s |
| 5.4 | 30 s | 90 s | 8 | 0.2 s into it | 30.1 s later, then after 1.7, 3.3, 6.5, 12.9 s |

- After a quiet time shorter than the gap, the variant's first call came 30 s after its last and no sooner;
  today's build called at once.
- After a quiet time longer than the gap, both builds called 0.2 s into the second burst, by the net.
  That call did not help, and neither build called again for 30.1 s.
  The 30 s are today's rule and not the variant's: a call of the net that did not help takes the gap to 30 s at once.
  After them the variant's gap doubled from under 2 s: it had returned.
- A process of the variant wrote 2,588 to 3,460 MiB in a run, against 19,898 to 23,799 on today's build.

### A cache dropped while the gap is at its ceiling

| Kernel | Ceiling | Asked by | Admitted after the drop | The guard's last call before the drop | From that call to the next |
|---|---|---|---|---|---|
| 6.8 | none | `TryReserve` | 0.6 s | 1.1 s before | 1.7 s |
| 6.8 | none | `Reserve` | 0.6 s | 1.1 s before | 1.7 s |
| 6.8 | 30 s | `TryReserve` | 29.6 s | 0.5 s before | 30.1 s |
| 6.8 | 30 s | `Reserve` | 29.1 s | 0.9 s before | 30.0 s |
| 5.4 | none | `TryReserve` | 8.2 s | 0.1 s before | 8.3 s |
| 5.4 | none | `Reserve` | 0.4 s | 1.1 s before | 1.5 s |
| 5.4 | 30 s | `TryReserve` | 28.8 s | 1.3 s before | 30.0 s |
| 5.4 | 30 s | `Reserve` | 0.2 s | 29.8 s before | 30.1 s |

Under a ceiling of 30 s the request was admitted at the next call, 30.0 to 30.1 s after the last one:
anywhere from at once to 30 s after the drop, by where in the gap the drop falls,
with a `Reserve` that waits as with `TryReserve`.
That is within the 45 s in which the net finds a cache dropped whole, and later than on today's build in 3 of 4 runs.
On today's build, one request on 5.4 was admitted 8.2 s after the drop:
the guard's last call ended 0.1 s before the drop, and its next came 8.3 s after that one.

### The cells of earlier plans, under a ceiling of 30 s

| Cell | 6.8 | 5.4 | Its report |
|---|---|---|---|
| `drop`, `TryReserve`, `GOGC=100` and `GOGC=off` | 30.0 s, 43.5 s | 36.8 s, 42.8 s | 31 to 45 s |
| `drop`, a `Reserve` that waits | 0.17 s, 0.17 s | 0.17 s, 0.17 s | 0.2 s |
| `drop` after 100 s held, `TryReserve` and `Reserve` | 25.5 s, 27.9 s | 27.6 s, 0.2 s | 20 to 30 s; a `Reserve` 0.2 s, at times 25 to 30 s |
| `droplate`, a drop after 240 s | 115.0 s | 115.2 s | within 185 s |
| `reclaim`, the first call collected | 9 of 9 | 8 of 9 | every run |
| `cliff`, the guard's calls on, 3 and 10 processes | no process skipped low | no process skipped low | none skipped |

- The one `Reclaim` on 5.4 that did not collect at its first call, small objects between kept ones at 30% of a processor,
  waited 103 ms behind a call of the guard and collected at its second call, 106 ms after the drop:
  within the 0.10 to 0.30 s of its report.
  The call it waited behind was the first call of that guard,
  so the gap of the variant was still nothing and held nothing.
- In `cliff` with the guard's calls off, the process that fills skipped low on both kernels, as in its report;
  the guard makes no call there and the rule has nothing to hold.

### The host

The host's 1-minute load was at most 3.72 over the runs.
No window of a cost run had more than 10 ms of steal time; it was not read in the other cells.

## The predictions

Held:

- Against the control every cell is over its aim, over the run and in the costliest 10 s,
  and the ceilings are not told apart.
  The cost of every cell was in its predicted range,
  but for one pair of today's build with 3 processes on 6.8: 18.1% against 18%.
- The loop is most of the cost under a ceiling.
- Net of the loop under 30 s, the mean of a kernel is 2.0% and 1.4% with 3 processes, predicted 1.2% to 2.8%,
  and 3.6% and 3.3% with 10, predicted 3% to 5.5%; under 60 s, 3.0% and 3.7%, predicted 2% to 4.5%.
  The costliest 10 s against the control that waits was within 1% to 5% and 3% to 10%.
- The calls by a process under a ceiling; no process killed.
- The waits double up to the ceiling and none is longer than the ceiling and a call; the gap returns after the quiet time.
- The two bursts, in every figure.
- A late drop found within 185 s; no process skips low in `cliff`.

Missed:

- A wait took 62 to 75 µs on 5.4 with 3 processes, and 10 to 29 µs beside today's build on 6.8, predicted 35 to 60 µs.
  So the loop under a ceiling on 5.4 with 3 processes was 3.6% to 4.3%, predicted 2% to 4%,
  and the loop of today's build on 6.8 was 0.4% to 1.4%, predicted 1.5% to 3.5%.
- Net of the loop, today's build took up to 17.7% with 3 processes on 6.8, predicted 10% to 15%,
  and 21.6% in one pair with 10 on 5.4, predicted up to 21%.
- A process of today's build called 187 to 209 times on 6.8 and 161 to 188 on 5.4 with 3 processes, predicted 170 to 195,
  and up to 154 times with 10 on 5.4, predicted up to 140.
- The share of today's volume was 6.8% with 3 processes on 6.8, predicted 7% to 11%,
  and 12.6% under 60 s on 5.4, predicted 13% to 21%.
- The longest time without an admission was outside its range by a few seconds in 6 of 10 cells;
  the most was 20.9 s on today's build with 10 processes on 6.8, predicted up to 15 s.
- Waiters on 5.4: the first waited 5.2 s on today's build and 5.1 s and 5.0 s under 30 s, predicted up to 4.5 s;
  under 60 s no waiter was returned by the net's call before the gap was over, predicted one in a run.
- `gapdrop` on 5.4: 8.2 s on today's build with `TryReserve`, predicted within 2 s;
  0.2 s under 30 s with a `Reserve`, predicted 28 to 31 s.
  The prediction was of the time after the drop; what is fixed is the time after the guard's last call.
- `drop` with `TryReserve` on 6.8: 30.0 s, predicted 31 to 45 s.
- `Reclaim` collected at its first call in 8 of 9 runs on 5.4, predicted every run.

## Conclusion

1. **By the plan's verification the variant does not pass.**
   Against the control the guards cost 4.4% to 5.5% of the CPU limit with 3 processes under a ceiling of 30 s,
   where the aim is 2%,
   and 17.0% to 21.8% with 10, where it is 5%; under 60 s, 17.1% to 21.7%.
   The costliest 10 s is over the aim in every cell.
2. **Most of that is the probe's loop and not the guards.**
   A refused caller of the probe asks again 10 ms later,
   and under a ceiling the processes are refused for nearly all of a run.
   Net of that loop, by the formula fixed before the runs,
   the guards cost 1.7% to 2.2% on 6.8 and 0.7% to 1.9% on 5.4 with 3 processes, and 2.5% to 4.6% and 2.7% to 3.9% with 10:
   at the aim with 3 processes on 6.8 and under it in the other three cells.
   Today's build costs 11.7% to 17.7% and 14.3% to 21.6% by the same reading.
   The costliest 10 s stays over the aim by this reading too, in 8 of 10 pairs under 30 s.
   The wait of 10 ms is the probe's and not a consumer's; which reading judges the aims is the owner's to say.
3. **A ceiling of 60 s buys nothing over 30 s** in cost, and halves what is admitted.
4. **What the variant takes away is throughput at the margin.**
   Processes held at the margin write 7% to 9% of what today's build admits them with 3 processes and 23% to 28% with 10,
   and one goes up to 30 s without an admission.
   The priorities of the specification put the guard's load before the throughput.
5. **What got worse, each by at most one ceiling:**
   a waiter that follows others at the margin waits up to 30.1 s where it waited 1.4 to 1.9 s;
   a second burst that begins within the gap gets its first call up to 30 s after the last, where it got it at once;
   a cache dropped whole with no call to `Reclaim`, while the gap is at its ceiling, is found up to 30 s later,
   where today's build found it in 0.4 to 8.2 s, and still within the 45 s of the net.
6. **What did not get worse:**
   no process was killed; the first waiter after a time with room; a burst after a quiet time longer than the gap;
   a cache dropped while the gap has not grown; a late drop; `Reclaim` after a shed; the level in `cliff`.

## Limits

- 3 pairs with 3 processes and 2 with 10 for each build on each kernel: the ranges are of 2 or 3 values.
- The reading net of the loop rests on the control that waits.
  It matched the refusals of a guarded run within 3.4% under a ceiling, and was 5% to 20% over them beside today's build,
  where the time of a wait on 6.8 was a quarter to two thirds of that in the other cells.
  Today's build is so far over the aim that the conclusion does not turn on it.
- The loop is the probe's.
  A consumer that asks again sooner, later or not at all has another loop, and its cost is not the guard's.
- The processes of the probe only reserve and drop.
  No process here does work that a refusal slows, and none whose memory grows when it is slowed.
  What the calls of 10 processes do to a main process under the same CPU limit, through throttling, was not read apart.
- The variant was measured only at the margin.
  That it costs what today's build costs where memory is not short is by the rule and not measured:
  its gap is nothing until the guard's first call of its own.
- The cells of earlier plans ran once, on the variant only, and are read against reports of other days.
  They hardly meet the rule: the guard's own calls are few in them.
  The rule is met by `herdgap`, `gapwaiters`, `gapbursts` and `gapdrop`, each of the last three once on each kernel.
- Two things seen on today's build, and not the variant's:
  after a quiet time, a call of the net that did not help is followed by 30 s without a call,
  while the process is at the margin again;
  and a waiter granted while a call still runs allocates during it, so the call can be judged not to have helped.
  Neither was measured apart.
- More processes than 10, a CPU limit under 300 millicores, and other ceilings than 30 s and 60 s were not measured.
