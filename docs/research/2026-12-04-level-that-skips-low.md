# A level that goes from normal to critical with no low between

- Date: 2026-12-04
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library of `4f7d60d`; the probe and the cells of the tag `exp/2026-12-04-level`

Superseded in part: a free heap a little smaller than the budget makes its holder skip low with the guard's own calls too,
and how often a level skips low at a rate is measured,
as [2026-12-05-remedies-for-a-level-that-skips-low.md](2026-12-05-remedies-for-a-level-that-skips-low.md) reports.

## Question

[Plan 015](../plans/015-level-that-skips-low.md) asks open question 15 of the [design](../design.md#open-questions):
does the level of a process go from normal to critical with no sample at low in between?
Two things can take a budget through the band of low between two samples:

- **The cliff.**
  The free heap of a process counts as its room only where the Go runtime layer binds first.
  When the other processes fill the cgroup until it binds, the whole free heap leaves the budget in one sample.
- **The speed.**
  The usage grows by more than the band within one sampling interval.

Under the steady growth of [plan 009](../plans/009-pressure-level-and-reclaim.md) the level never skipped low.

## Method

`kerneltest/guest/vm.sh oom` on each guest, parts `cliff` and `speed`;
each run is the probe and its spawned copies in a new transient systemd scope.
The memory limit is 1 GiB, the margin the default of 20%, 205 MiB, and `GOMEMLIMIT` 90% of the limit in every process.
The level is low while the budget is under 10% of the total, a band of 102 MiB, and critical at 0.
Every process has a guard and asks it nothing:
a process that asks is refused at the margin and does not take the room under it.

Both parts run in the normal case of the design envelope, 3 processes under one processor sampling every 100 ms,
and in its stress test, 10 processes under 300 millicores sampling every 500 ms.

- **`cliff`**, 5 runs of each cell on each kernel.
  One process keeps 128 MiB, writes 600 MiB more, drops it and collects, so that it holds a free heap of 600 MiB.
  From 4 s into the run with 3 processes and 8 s with 10, the others write buffers of 1 MiB and keep them,
  4% of a band in an interval with 3 processes and 11% with 10,
  until their own budget is 32 MiB under 0.
  With the guard's own calls to return memory, which is the default, and with `WithoutFreeOSMemory`.
- **`speed`**, 10 runs of each cell on each kernel.
  One process keeps 250 MiB and the others 200 MiB together; none holds a free heap,
  and the budget of each is about 360 MiB with 3 processes and 348 MiB with 10.
  From 3 s into the run with 3 processes and 5 s with 10, the one writes and keeps 400 MiB, or 392 MiB with 10,
  in buffers of 4 MiB from 4 goroutines, which leaves the budget of every process about 40 MiB under 0:
  at half a band in an interval, at one band, at two, and as fast as it can write.
  A band in an interval is 1 024 MiB a second with 3 processes and 205 MiB a second with 10.

A watcher in every process polls the guard's statistics ten times an interval,
takes a changed time of the last sample for a new sample,
and prints the level whenever it differs from that of the sample before, with both budgets and the free heap.

A process skips low when a sample reads critical and the sample before it read normal, from the time the filling starts.
Where the watcher was late by an interval or more since the sample before, the change counts as unobserved.
A run counts where no process was killed and every process reached critical.

The plan was written with its predictions and with this reading before the runs.

## Result

All 200 runs count: no process was killed, every process reached critical, and no change of level was unobserved.
The watcher's longest gap between two polls in a run was 11 to 30 ms with 3 processes and 100 to 141 ms with 10.

### The cliff

Runs of 5 in which a process skipped low, and the processes that did.

| Processes | The guard's calls | Kernel | Runs with a skip | The holder | The others | From low to critical |
|---|---|---|---|---|---|---|
| 3 | on | 5.4 | 0 | 0 of 5 | 0 of 10 | 2.5 to 2.7 s |
| 3 | on | 6.8 | 0 | 0 of 5 | 0 of 10 | 2.5 to 2.7 s |
| 10 | on | 5.4 | 0 | 0 of 5 | 0 of 45 | 5.0 s |
| 10 | on | 6.8 | 0 | 0 of 5 | 0 of 45 | 5.0 s |
| 3 | off | 5.4 | 5 | 5 of 5 | 0 of 10 | none for the holder |
| 3 | off | 6.8 | 5 | 5 of 5 | 0 of 10 | none for the holder |
| 10 | off | 5.4 | 5 | 5 of 5 | 0 of 45 | none for the holder |
| 10 | off | 6.8 | 5 | 5 of 5 | 0 of 45 | none for the holder |

- **With the guard's calls**, the holder's guard had made one call and its free heap was 0 in all 20 runs,
  by the first line that could show it.
  The lines come once a second: it was the line at about 1 s in 16 runs, an earlier one in 1, and the line at 2 s in 3,
  all 3 with 10 processes on 6.8.
  The filling started 2 s or more after.
  Every process then read low for 25 to 27 samples with 3 processes and for 10 with 10, and critical after.
- **With `WithoutFreeOSMemory`**, the free heap was 600 MiB when the filling started and stayed so.
  The holder read a budget of 581 to 583 MiB, and in the next sample one of 17 to 21 MiB under 0, in all 20 runs.
  The free heap was larger than the budget before in every one, which is what the plan required of a run of this cell.
  The others read low from before the filling, since the holder's free heap is usage to them,
  and critical as they filled; none skipped.

### The speed

Processes that skipped low, of 30 in the 10 runs with 3 processes and of 100 with 10.
Every paced run wrote within 1% of its rate.

| Processes | Bands in an interval | Rate, MiB/s | Kernel | Runs with a skip | Processes that skipped | Samples at low of the rest | Their time from low to critical | Budget before a skip, MiB |
|---|---|---|---|---|---|---|---|---|
| 3 | half | 512 | 5.4 | 0 | 0 of 30 | 2 in 25, 1 in 5 | 99 to 210 ms | |
| 3 | half | 512 | 6.8 | 0 | 0 of 30 | 2 | 189 to 210 ms | |
| 3 | one | 1 024 | 5.4 | 0 | 0 of 30 | 1 | 99 to 101 ms | |
| 3 | one | 1 024 | 6.8 | 0 | 0 of 30 | 1 | 90 to 110 ms | |
| 3 | two | 2 048 | 5.4 | 10 | 30 of 30 | | | 132 to 164 |
| 3 | two | 2 048 | 6.8 | 10 | 30 of 30 | | | 148 to 162 |
| 3 | flat out | 9 600 to 11 700 | 5.4 | 10 | 30 of 30 | | | 129 to 360 |
| 3 | flat out | 8 700 to 11 600 | 6.8 | 10 | 30 of 30 | | | 186 to 360 |
| 10 | half | 102 | 5.4 | 0 | 0 of 100 | 2 | 950 to 1 051 ms | |
| 10 | half | 102 | 6.8 | 0 | 0 of 100 | 2 | 950 to 1 049 ms | |
| 10 | one | 205 | 5.4 | 0 | 0 of 100 | 1 | 451 to 550 ms | |
| 10 | one | 205 | 6.8 | 0 | 0 of 100 | 1 | 450 to 550 ms | |
| 10 | two | 410 | 5.4 | 10 | 78 of 100 | 1 | 450 to 500 ms | 107 to 144 |
| 10 | two | 410 | 6.8 | 10 | 98 of 100 | 1 | 499 to 500 ms | 103 to 147 |
| 10 | flat out | 2 100 to 2 700 | 5.4 | 10 | 86 of 100 | 1 | 414 to 500 ms | 106 to 348 |
| 10 | flat out | 1 900 to 3 200 | 6.8 | 10 | 90 of 100 | 1 | 449 to 550 ms | 114 to 348 |

- The process that wrote skipped low in every run at two bands and flat out, 40 on each kernel, like the ones beside it.
- Flat out with 10 processes on 6.8, one of the 10 that did not skip read low before the filling started by its own clock:
  it had started later than the one that wrote.
- A sample that skipped read a budget of 5 to 47 MiB under 0.
- Flat out, the 400 MiB were written in 34 to 45 ms under one processor, less than half an interval,
  and the 392 MiB in 123 to 206 ms under 300 millicores, less than half an interval too.
- **The samples fell at one place in the interval.**
  The processes of a run start together and the filling starts a whole number of intervals into the run,
  so every sample came just after a whole number of intervals of the filling:
  803 of the 816 changes of level read after the filling started on 5.4, and 782 of 791 on 6.8,
  fell in the first fifth of an interval.
  The counts of the paced cells are what that place gives and not a share of all places.
  At two bands with 3 processes the budget is in the band from 126 to 176 ms after the filling starts,
  between two samples; at one band from 253 to 353 ms, with a sample in the middle.
  With 10 processes under 300 millicores the processes start further apart,
  which is the likelier cause of 78 against 98 than the kernel.

## The predictions

- **The cliff, with the guard's calls: the free heap returned within 2 s, before the filling; no skip.**
  Held, as far as lines once a second can show: returned by the line at 2 s in every run, and no process skipped.
- **The cliff, with `WithoutFreeOSMemory`: the holder skips in every run, the others do not.**
  Held, in 20 of 20 runs.
- **Half a band: no skip, two samples at low.**
  No process skipped.
  5 of the 30 processes with 3 on 5.4 read low for one sample and not two.
- **One band: under a fifth of the processes skip.**
  None did.
- **Two bands: 3 to 7 processes in 10 skip, and most runs have one.**
  Wrong: 10 in 10 with 3 processes, and 7.8 and 9.8 in 10 with 10.
  The prediction took the samples to fall anywhere in the interval; they fell at one place.
- **Flat out: every process in every run.**
  Held with 3 processes.
  Wrong with 10: 86 and 90 of 100, though every run had one.
  The writing took a quarter to two fifths of an interval there,
  which fits a process that started later and sampled inside it.
- **Open question 15 is not settled by this plan.**
  Held.

## Conclusion

- **A level skips low.**
  40 of the 80 runs of `speed` on each kernel and 10 of the 20 of `cliff` had a process that did.
  By the owner's rule of 2026-12-03 open question 15 stays open, and a plan of its own measures a remedy.
- **The cliff was seen only with the guard's own calls turned off.**
  The cliff needs a free heap at least as large as the budget.
  With the calls on, that is also when the guard asks for a call,
  and the call returned the free heap before the cgroup bound.
  With `WithoutFreeOSMemory` nothing returns it,
  and the process that holds it is the one whose level goes from normal to critical in one sample.
- **The speed is in the sampling.**
  The level is read from the last sample.
  Usage that crosses the band between two samples leaves no sample at low:
  it was seen at two bands in an interval and flat out, in the process that grows and in the ones beside it,
  and not at one band or half of one.
- **A reading, not a result: where the line lies.**
  By the arithmetic a growth of more than one band in an interval can skip low, wherever the samples fall badly,
  and a growth of one band or less cannot unless a sample is late.
  The runs agree with that at the one place their samples fell; they do not measure how often.
  In 1 GiB with the defaults, one band in an interval is 1 GiB a second sampling every 100 ms,
  and 205 MiB a second every 500 ms.
- **A reading, not a result: what a skip costs.**
  The level is a hint for a process that makes no query.
  A process that sheds at low and does more at critical loses the first step:
  its first sign is critical, with a budget already 5 to 47 MiB under 0 here.
  A process that asks the guard is refused at the margin whatever the level reads.

## Limits

- The samples fell at one place in the interval in every paced run.
  How often a level skips low at a rate, over all places, was not measured.
- One band in an interval is the edge: the time in the band equals the interval,
  and the longest gap between two samples reached 121 ms with 3 processes and 597 ms with 10.
  That no process skipped there is what the place of the samples gave.
- A free heap smaller than the budget was not measured.
  Read from the code, not measured:
  the guard asks for no call by its estimate of the garbage while the available amount is at least that estimate,
  and its net asks only once no collection has completed for 30 s or more;
  the budget falls by the free heap in the sample where the cgroup begins to bind.
  A free heap a little smaller than the budget would leave a band as narrow as the difference,
  which growth far slower than one band in an interval could cross between two samples,
  with the guard's calls on and before the net's call.
- A free heap that appears while the container is already short, in the time before the guard's call, was not measured.
- The time of the guard's call in `cliff` is known to the second, from lines once a second.
- The time from low to critical stands in for the lead time here, since no process asks.
  The specification's lead time is from low to the first refused request.
- Processes that ask the guard as they fill were not measured.
- 5 runs of each cell of `cliff` and 10 of `speed`: enough to show that a skip happens, not to give a rate.
- No remedy was tried.
