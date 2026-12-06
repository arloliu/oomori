# The runs a release owes, before v1.0.0

- Date: 2026-12-07
- Kind: measurement on real kernels
- Kernels: 6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2; 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1;
  each under QEMU with KVM, 4 GiB, 2 processors, one guest at a time
- Go: 1.26.8, the probes built without cgo and copied in
- Commit: `2a5f9ed`, the library, the probes and the guest scripts
- Not measured: the kill runs, the cost runs on 5.4, arm64

## Question

Since v0.1.0 one change touches what a sample does: `bafa615` reads a sample's files by the bare descriptor,
counts the fields of a line of `/proc/meminfo` without a slice,
and keeps `Level` off the cache line of the available amount.
It changes no rule of the guard: what is admitted, when a sample is taken and when memory is returned are as in v0.1.0.
Its [report](2026-12-06-sample-system-calls-and-guard-layout.md) is of a workstation,
with the benchmarks of the query path, and names the two target kernels as not run.

By the steps of a release such a change owes, before a tag:
the fuzz target of the parser, the `resolve` and `guard` parts of `kerneltest/guest/vm.sh` on both target kernels,
and the cost runs.
Do they pass at the commit to be released, and is the cost what it was?

## Method

All of it ran from one checkout of the commit above, from 2026-12-06 20:38 to 2026-12-07 02:20.

- **The parser:** `FuzzParseMeminfo` for 30 s.
- **The levels, on each kernel:** `vm.sh resolve`, and `vm.sh guard` with the parts
  `rename`, `cost`, `burst`, `stall` and `degraded`, each called by itself; on 6.8 `controller` as well,
  which cgroup v1 has no case for.
- **The cost, on 6.8:** `vm.sh oom` with the cells of the report that last confirmed it,
  [that of 2026-12-04](2026-12-04-one-gap-with-a-ceiling.md), as many times as there:
  `herdgap` twice, and `costlong`, `gapwaiters` and `gapdrop` once.
  `herdgap` was then run twice more, the second run below.
  That was decided after the first was read: one pair of two counted for each number of processes,
  and one process had made 40 calls.

The cost is read as in that report.
Processor time is that of the scope in windows of 10 s, the first window left out.
The cost against the control is the guarded run less the control, over the 290 s that are left,
as a share of the CPU limit;
net of the loop it is the guarded run less the control that waits as a refused caller does.
The costliest 10 s is the largest window of the guarded run less the largest of the control that waits.
A pair counts where no process was killed and the guest had under 100 ms of steal time in every window.

The raw output of 2026-12-04 was read again by the same script.
It gives the report's cost against the control, its costliest 10 s
and its figures over heaps that are all live, to the digit.
Net of the loop it gives 1.9%, 3.5% and 2.4% where the report has 2.0%, 3.9% and 3.0%:
how the report took those from the output was not recovered, and the figures of that day below are the script's.

The host ran other work beside the guests.
Its load was logged every 10 s from the cost runs on: the one-minute load was 1.1 to 14.6,
above 6 in 21 lines, all in the first 50 minutes, while `herdgap` ran the first time.
In the second run of `herdgap` it was 1.1 to 2.7.
`resolve` and the parts `rename`, `controller`, `cost` and `burst` ran before that,
with a one-minute load of 2.2 to 16.9 read at the end of each.

## Result

No process was killed in any run.
Every guard that prints its state at the end read healthy:
in `rename`, `controller` and `cost`, and in the guarded processes of `herdgap`, `costlong` and `gapdrop`.
`burst`, `stall` and `gapwaiters` print no state, and `degraded` prints its failed samples.

### The parser and the levels

`FuzzParseMeminfo` made 7.6 million executions and passed.

| | 5.4, cgroup v1 | 6.8, cgroup v2 |
|---|---|---|
| `resolve` | 96 lines of `OK`, none of `FAIL` | 106 lines of `OK`, none of `FAIL` |
| `guard rename` | healthy; the total went from 402653184 to 335544320, read at 3.3 s | the same, read at 3.3 s |
| `guard controller` | no such case | both views read the new level and 335544320 at 3.2 s, the change made 3.0 s after `READY` was seen |
| `guard cost`, one guard at 100 ms for 30 s | 298 µs an interval, the control with two tickers 108 µs; three levels, no failed sample | 243 µs, the control 89 µs; two levels, no failed sample |
| `guard burst` | 12 runs of 12 ended | 12 runs of 12 ended |
| `guard stall`, 150 s each | 4 runs of 4 ended; with the guard's calls on, the widest gap between admissions was 29.9 s | 4 of 4; 29.9 s and 30.0 s |
| `guard degraded`, one hour at 100 ms and at 250 ms | 36000 and 14399 samples, none failed, no degraded and no stale poll | 35999 and 14399, none failed, no degraded and no stale poll |

The counts of `resolve` are those of the [runs before](2026-12-06-cgroup-files-kept-open.md).
`stall` has no condition to pass.
With the guard's calls on, the widest gap between admissions is the ceiling of the gap between those calls, 30 s.
With them off it was 2 min 29 s in both runs on 6.8, the time after which the Go runtime collects by itself,
and 35.8 s and 0.1 s on 5.4.

### Processes held at the margin

Calls to `debug.FreeOSMemory` by each process in 300 s, and the cost as a share of the CPU limit.

| Processes | | Counts | Calls by a process | Cost against the control | Net of the loop | Costliest 10 s against the control that waits |
|---|---|---|---|---|---|---|
| 3 | first run, pair 1 | no | 13 | 4.2% | 2.2% | +4.0% |
| 3 | first run, pair 2 | yes | 13 | 4.5% | 1.7% | +3.2% |
| 3 | second run, pair 1 | yes | 13 | 4.2% | 1.5% | +2.6% |
| 3 | second run, pair 2 | yes | 12 to 13 | 4.4% | 1.6% | +2.9% |
| 3 | 2026-12-04, the pair that counted | | 12 to 14 | 4.4% | 1.9% | +3.1% |
| 10 | first run, pair 1 | yes | 10 to 40 | 16.2% | 3.6% | +5.8% |
| 10 | first run, pair 2 | no | 10 to 23 | 16.9% | 2.8% | +9.5% |
| 10 | second run, pair 1 | yes | 11 to 26 | 17.2% | 3.7% | +5.8% |
| 10 | second run, pair 2 | yes | 11 to 29 | 17.4% | 3.4% | +8.6% |
| 10 | 2026-12-04, two pairs | | 10 to 20, 11 to 15 | 16.7%, 16.4% | 3.5%, 2.4% | +4.1%, +3.7% |

- In the first run pair 1 with 3 processes does not count:
  its guarded run had steal time in 12 of 30 windows, up to 3.3 s in one, while the host's load was at its highest.
  Pair 2 with 10 processes does not count: its guarded run had 360 ms and 110 ms in two windows.
  The pairs that count had at most 20 ms in a window, and every pair of the second run at most 10 ms.
- With 3 processes a process made 13 calls, and 12 in one of twelve.
- With 10 processes most made 10 to 12 calls, once in 30 to 31 s over their last six calls.
  In each of the four guarded runs one or two processes made more:

  | | Calls | Helped | The times of its calls |
  |---|---|---|---|
  | first run, pair 1 | 40 | 33 | 1 to 27 s from one call to the next, to the end of the run |
  | first run, pair 1 | 19 | 16 | 12 calls in the first 62 s, and once in 30 to 31 s from there on |
  | first run, pair 2 | 23 | 21 | 17 calls in the first 102 s, and once in 30 to 31 s from 126 s on |
  | first run, pair 2 | 18 | 18 | 10 calls in the first 58 s, and once in 30 to 31 s from 75 s on |
  | second run, pair 1 | 26 | 22 | 1 to 30 s from one call to the next, to the end of the run |
  | second run, pair 2 | 25 | 20 | 1 to 28 s from one call to the next, to the end of the run |
  | second run, pair 2 | 29 | 25 | 24 calls in the first 142 s, and once in 30 to 31 s from 158 s on |

  So in three of the four runs one process of ten did not settle at one call in 30 s:
  its gap returned again and again before it reached the ceiling.
  On 2026-12-04 the most was 20 calls, by a process that called once in 30 s from 108 s on;
  the variant measured before it had 44.
- All calls helped but at most one in a process with 3 processes;
  with 10, apart from the processes of the table, all but one in at most one process of a run,
  and all but two in one process of the first run.
- The longest time a process went without an admission was 19.4 to 29.6 s with 3 processes and 25.4 to 36.9 s with 10;
  on 2026-12-04 it was 11.5 to 28.5 s.
  The process with 36.9 s, in pair 1 of the first run, called 37 s after a call of its own once, and 44 s once.

### Heaps that are all live

Over 590 s, guards less the same processes without a guard; one run of each.

| | Calls by a process | None helped | Cost, % of the limit | Aim | Costliest 10 s, with guards and without | 2026-12-04 |
|---|---|---|---|---|---|---|
| 3 processes, one processor | 3 | yes | 0.7 | 2 | 344 ms and 447 ms | 0.8; 341 ms and 341 ms |
| 10 processes, 300 millicores | 2 to 3 | yes | 1.6 | 5 | 464 ms and 560 ms | 1.9; 384 ms and 456 ms |

The steal time was at most 10 ms in a window.

### Waiters that follow one another

How long each request waited, in seconds, in the order they were asked.

| Ceiling | Before the quiet time | After it | Calls | Processor time of the scope |
|---|---|---|---|---|
| 30 s | 0.0, 0.1, 2.9, 5.6, 11.1, 22.1, 30.1, 30.1, 30.1 | 0.0, 3.2, 6.3, 12.4, 24.7 | 14 | 2.9 s |
| 5 s | 0.0, 0.2, 1.4, 2.6, and 23 more of 5.1 | 0.0, 0.1, 1.8, 3.4, and 10 more of 5.1 | 40 | 5.9 s |

On 2026-12-04 the waits were the same to 0.8 s, the calls 14 and 40, and the processor time 3.1 s and 6.0 s.

### A cache dropped while the gap is at its ceiling

| Asked by | Admitted after the drop | The guard's last call before the drop | From that call to the next | 2026-12-04 |
|---|---|---|---|---|
| `TryReserve` | 44.6 s | 0.3 s before | 44.8 s | 28.2 s; 30.0 s |
| `Reserve` | 29.7 s | 0.3 s before | 30.0 s | 29.5 s; 30.0 s |

Both were admitted at the guard's next call.
With `TryReserve` that call came 44.8 s after the one before, where it came after 30.0 s on 2026-12-04.
The [guide](../guide.md#the-collections-the-guard-makes) gives 30 to 45 s for a cache dropped with nothing allocated after,
and the rule has it: with no caller in line and no estimate of the garbage,
the call waits 30 s and up to half as much again by a share drawn for each collection.
Which of the rule's reasons asked for the call in either run was not traced.

## Conclusion

1. **What the change owes is run, and nothing failed.**
   The fuzz target and the resolver's checks passed.
   The guard read a cgroup replaced under it, and on 6.8 a controller enabled under it,
   and an hour of load had no failed sample; the bursts and the stalls ran to the end, with no condition of their own.
   That is on 5.4 and on 6.8, at the commit named above.
2. **Where memory is not short the cost is within the aims**: 0.7% against 2% and 1.6% against 5%,
   as on 2026-12-04, and the costliest 10 s is under that without a guard.
3. **At the margin the cost is near what it was** in the six pairs that count.
   With 3 processes it is 4.2% to 4.5% against the control, where it was 4.4%,
   and 1.5% to 1.7% net of the loop, where it was 1.9%.
   With 10 it is 16.2% to 17.4%, where it was 16.4% and 16.7%,
   and 3.4% to 3.7% net of the loop, where it was 2.4% and 3.5%: up to one percent of the limit more.
   By the specification the guards are not judged by these figures at the margin, but by how often a process calls.
4. **With 10 processes one process of a run can go on calling more often than once in 30 s.**
   In three of four runs one process made 25, 26 and 40 calls in 300 s and did not settle;
   the others made 10 to 12, or more at first and then one in 30 s.
   On 2026-12-04 no process of two runs did so, and the variant measured before it had one with 44.
   As read from the times of the calls, the gap of such a process returns before it reaches the ceiling;
   the rule returns the gap once the room has not been short for as long as the gap is.
   The change under test does not touch that rule, and v0.1.0 has it as it is here.
   Two runs then and four now do not show whether it is more frequent than it was.
5. Waiters that follow one another wait as they did,
   and a cache dropped with no call to `Reclaim` was admitted within the 30 to 45 s the guide gives.

## Limits

- One run of each cell but `herdgap`, which has six pairs that count of eight:
  the host was not idle in the first run.
  The figures are read against those of 2026-12-04 and are not a distribution.
- The revision of 2026-12-04 and v0.1.0 were not run again beside this one,
  so the runs do not say when a process that does not settle became as frequent as here, or whether it always was.
- The cost runs are of 6.8 only, as the confirmation of 2026-12-04 was.
- No kill run was made: no rule of the guard changed since v0.1.0, whose kill runs are
  [those before the first release](2026-12-06-kill-runs-before-the-first-release.md).
- Why one process of ten keeps returning its gap was read from the times of its calls and not examined further.
- Net of the loop is the script's figure, for this run and for 2026-12-04;
  the report of that day has other figures for it.
- The benchmarks of the query path were not run again here; they are in the report of the change.
