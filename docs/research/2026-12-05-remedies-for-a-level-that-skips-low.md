# Remedies for a level that skips low

- Date: 2026-12-05
- Kind: measurement on real kernels
- Kernels: 6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library, the probe and the cells of `441c363`;
  the variant of the tag `exp/2026-12-05-level-read`, which is that revision with the level read without the free heap

## Question

[Plan 015](../plans/015-level-that-skips-low.md) found that the level of a process can go from normal to critical,
with no sample at low between ([report](2026-12-04-level-that-skips-low.md)),
by the speed of the growth and beside a free heap that leaves the budget in one sample.
[Plan 018](../plans/018-level-that-does-not-skip-low.md) measures a remedy for each,
by the owner's choices of 2026-12-04:

- **The speed**: with no change to the code, is there a band of low that the documentation can name, which does not skip?
- **The free heap**: how often does a process skip low beside a free heap a little smaller than its budget, as built?
  And what does a level read without the free heap remove, and what does it cost?

By the owner's choice of 2026-12-05 the runs are cut to about three hours, on 6.8,
with each cell once on 5.4 for the direction.

## Method

`kerneltest/guest/vm.sh oom` on each guest;
each run is the probe and its spawned copies in a new transient systemd scope.
The memory limit is 1 GiB, the margin the default of 20%, 205 MiB, and `GOMEMLIMIT` 90% of the limit in every process.
The level is low while the budget is under 10% of the total, a band of 102 MiB, and critical at 0;
it returns to normal over 12%, 123 MiB.
As in plan 015 there are 3 processes under one processor sampling every 100 ms,
or 10 under 300 millicores sampling every 500 ms, and no process asks its guard for anything.

A watcher in every process polls the guard's statistics ten times an interval
and prints the level whenever it differs from that of the sample before.
A process skips low when a sample reads critical and the sample before it read normal, from the time the filling starts.
A run counts where no process was killed, every process that the cell fills reached critical,
and no change of level was unobserved.

- **`speeddrawn`**: the cell `speed` of plan 015,
  one process that keeps 250 MiB and then writes 400 MiB, or 392 MiB with 10, beside others that keep 200 MiB together.
  Each process starts after a wait drawn from 0 to one interval, and the writing starts a time drawn the same way later,
  so that every guard samples at its own place in the interval.
  The growth in an interval is half the default band, one band or two;
  and two default bands with a band of 20% set by `WithLowLevel`, which is one such band.
  60 runs of the rows at half a band and with the wider band, 20 of the two others.
- **`cliffnear`**: the cell `cliff` of plan 015 with a smaller free heap.
  One process, the holder, keeps 128 MiB and holds a free heap of 563 MiB or of 503 MiB,
  20 MiB and 80 MiB under its budget of 583 MiB; it starts after a wait drawn from 0 to one interval.
  From 4 s into the run with 3 processes and 8 s with 10, the others fill the container at half a band in an interval.
  With the guard's own calls to return memory, which is the default, and with `WithoutFreeOSMemory`.
  5 runs of each cell on each build.
- **`cliff`**, of plan 015, with a free heap of 600 MiB, larger than the budget: 5 runs of each cell on the variant.
  Today's build is that of plan 015's report.
- **`cliffhold`**: the holder with the free heap of 563 MiB and 3 processes;
  the two others write 29 MiB each from 4 s on and keep it, for 100 s.
  The kernel then leaves the container 58 MiB above the margin, inside the band, while the holder's budget is 583 MiB.
  With the calls and without, twice on each build.

**The variant** reads the level from the budget as it would be with no free heap added to the room the kernel reports:
the lesser of the kernel's room and the headroom of the Go runtime layer, less the margin.
The budget, and what the guard admits, are as built.
Its cost is read as the time a process is under normal
while its budget is above the line at which the level returns to normal.

The host's load was logged every 10 s; its average was above 3 in 24 of 1 030 readings.
No cell reads processor time.

## Result

No process was killed, no change of level was unobserved, and every run counts.
The draws of `speeddrawn` fell evenly: 57 to 79 in each tenth of the interval with 3 processes, 165 to 195 with 10.

### The speed

On 6.8. A row has 3 or 10 processes in each run.

| Processes | Band of low | Growth in an interval | Rate, MiB/s | Runs with a skip | Processes that skipped | From low to critical, the rest |
|---|---|---|---|---|---|---|
| 3 | 10% | half a band | 512 | 0 of 60 | 0 of 180 | 90 to 211 ms |
| 3 | 10% | one band | 1 024 | 1 of 20 | 1 of 60 | 89 to 111 ms |
| 3 | 10% | two bands | 2 048 | 19 of 20 | 35 of 60 | 90 to 110 ms |
| 3 | 20% | one band of 20% | 2 048 | 1 of 60 | 1 of 180 | 89 to 111 ms |
| 10 | 10% | half a band | 102 | 0 of 60 | 0 of 600 | 499 to 1 501 ms |
| 10 | 10% | one band | 205 | 2 of 20 | 2 of 200 | 450 to 1 001 ms |
| 10 | 10% | two bands | 410 | 20 of 20 | 99 of 200 | 449 to 551 ms |
| 10 | 20% | one band of 20% | 410 | 1 of 60 | 1 of 600 | 450 to 551 ms |

- **With a band of twice the growth in an interval no process skipped**: none of 780 processes in 120 runs.
- **With a band of once the growth 5 processes of 1 040 skipped, and none by a late sample.**
  Each of the five samples came 99 to 500 ms after the one before, one interval.
  The sample before read a budget under 3 MiB above the line, and the budget then fell 2 to 4 MiB more than one band:
  the budget of a process falls a little faster than the bytes that are written.
- **A wider band does what a slower growth does.**
  At two default bands in an interval, a band of 20% skipped as the default band does at half that rate:
  1 process of 180 and 1 of 600, against 1 of 60 and 2 of 200.
- At two bands in an interval 58% and 50% of the processes skipped, where the arithmetic gives half.

### A free heap a little smaller than the budget, as built

On 6.8, the holder in 5 runs of each cell.
None of the others skipped low in any run, 220 processes.
The holder's guard made no call before the filling, and its free heap was 562 to 563 MiB or 503 MiB when it started.

| Processes | Under the budget | The guard's calls | The holder skipped | What the watcher saw of the holder |
|---|---|---|---|---|
| 3 | 20 MiB | off | 3 of 5 | critical at once, or low for one sample and critical |
| 10 | 20 MiB | off | 2 of 5 | the same |
| 3 | 80 MiB | off | 0 of 5 | low for 1 or 2 samples, 100 to 200 ms, and critical |
| 10 | 80 MiB | off | 0 of 5 | low for 1 or 2 samples, 500 to 1 000 ms, and critical |
| 3 | 20 MiB | on | 0 of 5 | low for 9 to 11 ms, and normal after the call |
| 10 | 20 MiB | on | 1 of 5 | in 1 run critical for one poll, 50 ms, and normal; in 4 nothing |
| 3 | 80 MiB | on | 0 of 5 | low for 10 to 11 ms, and normal after the call |
| 10 | 80 MiB | on | 0 of 5 | nothing |

- **With `WithoutFreeOSMemory` the holder skipped in 5 runs of 10 at 20 MiB, and in none at 80 MiB.**
  The budget fell from 583 MiB to what was under it in one sample, and the others took that at half a band in an interval:
  the sample read 19 MiB above 0 to 28 MiB under it at 20 MiB, and 32 to 79 MiB above at 80 MiB.
- **With the guard's calls the same sample is read, and the call that follows it returns the free heap.**
  The level was back at normal with the next sample, 11 to 12 ms later, with a budget of 536 to 576 MiB.
  With 10 processes the watcher polls every 50 ms and saw the sample before the call in 1 run of 10;
  that one read 27 MiB under 0, from normal: a skip, for the time of one call.
- **With 3 processes and 20 MiB the calls-on cell did not exercise the skip.**
  Which level the sample reads follows where it falls in the interval.
  Over the runs with 3 processes and 20 MiB on both builds,
  the sample read above 0 where the holder started 36 ms or less into the interval,
  and under 0 where it started 41 ms or more.
  The five runs with the calls on drew 4, 9, 20, 26 and 30 ms.
  So that row shows nothing about the calls: by the row with 10 processes a sample under 0 is read with them too.
- After the free heap was returned the others filled on,
  and the holder read low for 2 to 3 samples and critical after.

### The level read without the free heap

On 6.8, the holder in 5 runs of each cell.
The time is the range, over the runs, of the time under normal with a budget above 123 MiB.

| Cell | Processes | The guard's calls | The holder skipped, as built | On the variant | Under normal with a budget above the band, on the variant |
|---|---|---|---|---|---|
| `cliff`, 600 MiB | 3 | off | 5 of 5, plan 015 | 0 of 5 | 6.3 to 6.4 s, from its start |
| `cliff`, 600 MiB | 10 | off | 5 of 5, plan 015 | 0 of 5 | 11.5 s, from its start |
| `cliff`, 600 MiB | 3 | on | 0 of 5, plan 015 | 0 of 5 | 0 to 100 ms |
| `cliff`, 600 MiB | 10 | on | 0 of 5, plan 015 | 0 of 5 | 0 to 500 ms |
| 20 MiB under | 3 | off | 3 of 5 | 0 of 5, not exercised | 4.0 s, from its start |
| 20 MiB under | 10 | off | 2 of 5 | 0 of 5 | 0.5 to 1.0 s in 4 runs, 7.5 s in 1 |
| 20 MiB under | 3 | on | 0 of 5, not exercised | 0 of 5, not exercised | 4.0 s, from its start |
| 20 MiB under | 10 | on | 1 of 5 | 0 of 5 | 0.5 s |
| 80 MiB under | 3 | off | 0 of 5 | 0 of 5 | 100 ms |
| 80 MiB under | 10 | off | 0 of 5 | 0 of 5 | 0 to 500 ms |
| 80 MiB under | 3 | on | 0 of 5 | 0 of 5 | 0 to 100 ms |
| 80 MiB under | 10 | on | 0 of 5 | 0 of 5 | 0 to 500 ms |

On today's build that time is 0 in every cell.
On neither build did any of the others skip low.

- **No holder skipped low on the variant**, in 60 runs.
  Where the holder was at normal when the filling started, it read low for up to two samples before critical,
  or before its guard's call: up to 1 000 ms with 10 processes, and up to 200 ms with 3 at 80 MiB.
- **With 3 processes and 20 MiB the variant's holder was not at normal when the filling started**, in 10 runs of 10,
  so those rows do not show a level that passes through low.
  At its start the holder keeps 563 MiB that it has not dropped yet, and its first sample reads a budget of 20 MiB, low,
  on both builds.
  Once the memory is dropped and collected the budget is 583 MiB and today's build reads normal with the next sample.
  The kernel then leaves 118 to 120 MiB above the margin,
over the line of low and under the 123 MiB at which a level returns:
  the variant stayed at low, for the 4 s before the filling.
  With 10 processes the first sample comes after the drop, and the holder was at normal in 9 runs of 10;
  the one that was not read low for 7.5 s.
- **In `cliff` with `WithoutFreeOSMemory` the variant's holder read what the others read**:
  low from its start, since the kernel leaves little beside a free heap of 600 MiB,
  and critical 6.1 s into the run with 3 processes and 11.5 s with 10, before its budget fell:
  for 4 to 5 samples with 3 processes, 400 to 500 ms, and for one with 10, 500 ms.
  In those samples `Level` was critical while `Available` was 582 MiB.

### A container held inside the band

`cliffhold`, 3 processes, for 100 s.
Once they had written, the others read low to the end of the run on both builds, with a budget of 58 to 59 MiB.

| Build | The guard's calls | The holder's level | Its free heap returned |
|---|---|---|---|
| today's | on | normal | by the net, between 38 and 45 s into the run |
| today's | off | normal | not returned |
| the variant | on | low until the net's call, 37.0 and 38.3 s; normal after | by the net, 37.1 and 38.4 s into the run |
| the variant | off | low for the whole run, 99.8 s | not returned |

- The holder's budget was 582 to 583 MiB throughout, on both builds.
- The first sample of the holder read low on both builds, as above, so the variant's holder was at low from its start,
  4 s before the others wrote.
- With the calls on, nothing returned the free heap but the net, which waits 30 s or more after a collection:
  the guard asks for a call of its own only when the room is short of its estimate of the garbage, and 583 MiB is not.

### On 5.4

Each cell once.
Every cell went the way it did on 6.8.

- The speed: no process skipped at half a band, at one band or with the wider band;
  at two bands 1 of 3 and 3 of 10 did.
- As built, with `WithoutFreeOSMemory` and 20 MiB: the holder skipped with 10 processes,
  and read low for one sample with 3, where it started 11 ms into the interval.
  With 80 MiB it did not skip.
  With the calls on the watcher saw nothing of the holder at the call.
- The variant: no holder skipped.
  In `cliff` with `WithoutFreeOSMemory` it was under normal with a budget above the band for 6.4 s and 12.0 s,
  and critical with a budget of 582 MiB for 500 ms and 1 000 ms.
  With 20 MiB and 10 processes it read low for two samples before critical or the call.
- `cliffhold`: on today's build the holder read normal for the whole run;
  on the variant, low until the net's call at 35.2 s, and with `WithoutFreeOSMemory` for the whole run.

### The predictions

Written in the plan before the runs.

| Prediction | |
|---|---|
| Half a band in an interval: no process skips in 60 runs | held |
| One band, default and wider: under a tenth of the processes skip | held: 0.2% to 1.7% |
| and those by a sample that is late | missed: the five samples were on time |
| Two bands: 4 to 6 processes in 10 skip; a run with a skip in at least 15 of 20 and 19 of 20 | held: 58% and 50%; 19 and 20 |
| As built, calls off, 20 MiB: the holder skips in 2 to 5 runs of 5; at 80 MiB never, low for one or two samples | held |
| As built, calls on: under normal for one call, under 50 ms with 3 processes | held: 9 to 11 ms |
| and with 3 processes the sample before the call reads critical in 2 to 5 runs of 5 | missed: 0 of 5, by where the five draws fell |
| With 10 processes the watcher sees it in under half the runs | held: 1 of 10 |
| The others never skip | held |
| The variant: no holder skips | held, with the rows above that were not exercised |
| Its time above the band with `WithoutFreeOSMemory`: 2.5 to 3.5 s and 5 to 6 s in `cliff` | missed: 6.3 to 6.4 s and 11.5 s, counted from the start of the process and not from the filling |
| 100 to 200 ms and 500 to 1 000 ms at 20 MiB | missed with 3 processes, 4.0 s; held with 10 in 4 runs of 5 |
| at most one sample at 80 MiB | held |
| `cliffhold` as built: normal for the whole run | held |
| `cliffhold` on the variant: low from about 5 s, to the end, or to the net's call 31 to 46 s into the run | held for the end; missed for the start, 0.1 s |

## Conclusion

1. **The speed has its advice.**
   No process skipped low where the band of low was twice the growth in an interval, in 120 runs,
   which puts the chance that a run has a skip under 5% with 95% confidence in each of the two envelopes.
   A band of once the growth is not enough: 1 process in 200 skipped, with every sample on time.
   A band widened by `WithLowLevel` behaves as the default band does at the same ratio of band to growth,
   measured at a ratio of one;
   that a widened band of twice the growth does not skip is inferred from that, and not measured.
2. **As built, a free heap a little under the budget makes its holder skip low, with the guard's calls and without.**
   The budget falls to what is under it in one sample.
   With `WithoutFreeOSMemory` the holder skipped in half the runs at 20 MiB under the budget and in none at 80 MiB,
   and stays at critical.
   With the calls on, the sample is the same and the level is back at normal one call later, 11 to 12 ms:
   the skip was seen once, and lasts the time of a call.
   Plan 015 saw the cliff only with the calls off because its free heap was larger than the budget,
   where the guard calls before the cgroup binds.
3. **A level read without the free heap removes the skip**: no holder skipped in 60 runs.
   The 10 with 3 processes and 20 MiB show nothing, the holder being at low before the filling.
4. **Its cost is a level that does not follow the budget.**
   The holder reads the level of the processes beside it.
   It reads low for as long as the kernel's room is in the band and the free heap is not returned,
   while its budget and what it is admitted are 583 MiB:
   37 to 38 s with the guard's calls, until the net's call, and the whole run with `WithoutFreeOSMemory`.
   A level that was low stays low after the memory is dropped,
   until the free heap is returned or the room is over the line.
   With `WithoutFreeOSMemory` it read critical for 400 to 500 ms while 582 MiB was available.

## Limits

- 5 runs of each cell beside a free heap, and 2 of `cliffhold`: enough to show the direction, not a rate.
  5.4 has one run of each cell.
- The rows with 3 processes and 20 MiB did not exercise the skip with the calls on, nor on the variant.
- With the calls on the dip lasts about 10 ms; with 10 processes the watcher polls every 50 ms and misses most of them,
  so how often that sample reads critical is not measured there.
- A band of twice the growth was run with the default band alone, and one free heap of each size.
- What a caller does with a level was not run: no process shed at low or at critical.
- Not run on the variant: a caller that drops memory at low and calls `Reclaim`, which returns the free heap at once.
