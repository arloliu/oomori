# 015 — A level that skips low

- Status: done

## Goal

Measure whether the level of a process goes from normal to critical with no sample at low in between,
when a burst or the other processes fill the cgroup at once.
This is open question 15 of the [design](../design.md#open-questions):
the free heap counts as room only where the Go runtime layer binds first,
so when the usage of other processes makes the cgroup bind, the whole of it leaves the budget in one sample.
Under the steady growth of [plan 009](009-pressure-level-and-reclaim.md) the level never skipped low.

## Scope

The level is low while the budget is under a tenth of the total, a band of 102 MiB in 1 GiB, and critical at 0.
Two things can take a budget through that band between two samples, and each has its cells.

In scope:

- **The cliff**, cell `cliff`: the free heap of a process leaves its budget in one sample.
  A process keeps 128 MiB and holds a free heap of 600 MiB, more than its budget:
  by the arithmetic of the budget that is what the cliff needs to end at critical.
  The other processes ask the guard nothing and fill the container slowly,
  4% of a band in an interval with 3 processes and 10% with 10,
  until their own budget is 32 MiB under 0, so nothing but the cliff can skip a level.
  With the guard's own calls to return memory, which is the default, and with `WithoutFreeOSMemory`.
- **The speed**, cell `speed`: the usage grows by more than the band within one interval.
  One process keeps 250 MiB and the others 200 MiB together; none holds a free heap.
  The one then writes, without asking, what takes the budget of all of them about 24 MiB under 0,
  which `speedcal` measured:
  at half a band in an interval, at one band, at two, and as fast as it can write.
- Both in the normal case of the design envelope, 3 processes under one processor sampling every 100 ms,
  and in its stress test, 10 processes under 300 millicores sampling every 500 ms; 1 GiB, the default margin,
  `GOMEMLIMIT` at 90% of the limit.
- The instrument.
  A watcher in every process polls the guard's statistics ten times an interval,
  takes a changed time of the last sample for a new sample,
  and prints the level whenever it differs from the sample before.

Out of scope:

- A remedy; if a run skips low, a plan of its own measures one.
- Processes that fill the container and ask the guard: refused at the margin, they do not take the room under it.
- A free heap that appears while the container is already short, in the time before the guard's call.

Comes after [014-calls-that-help-under-stress.md](014-calls-that-help-under-stress.md) by the owner's choice.

## Steps

- [x] The probe's workload `fill` and its watcher; the cells `cliff`, `speedcal` and `speed` of the guest script.
- [x] A calibration: each cell once on each kernel.
- [x] Predictions, written before the runs.
- [x] `cliff`, 5 runs of each of its 4 cells, and `speed`, 10 runs of each of its 8 cells, on both target kernels.
- [x] The report, and the design brought up to date.

## Calibration

One run of each cell on each kernel, not a result.

- The process that makes the free heap reads critical once as it starts, by the Go runtime's own term:
  it maps 728 MiB before it drops 600.
  The levels are read from the time the filling starts.
- With the guard's calls, the free heap was returned within a second, before the others started to fill;
  the process then read low and critical as they did, 2.5 s and 5 s apart.
- With `WithoutFreeOSMemory` the free heap stayed whole for the run,
  and the process went from a budget of 611 MiB to one of 18 to 23 MiB under 0 in one sample.
  The others read low from the start: the free heap is in the usage of the container.
- The one process of `speed` writes 400 MiB beside 2 others and 392 MiB beside 9, on both kernels.
  Flat out it wrote them in 39 ms under one processor and in 177 ms under 300 millicores, and every process skipped low.
  At half a band and at one band in an interval none did, in one run of each on 6.8.

## Predictions

Written after the calibration and before the runs.

- **The cliff, with the guard's calls.**
  The guard returns the free heap within 2 s, before the filling starts, in every run.
  No process skips low.
- **The cliff, with `WithoutFreeOSMemory`.**
  The process that holds the free heap skips low in every run, on both kernels.
  The others do not.
- **Half a band in an interval.**
  No process skips low; two samples read low.
- **One band in an interval.**
  Under a fifth of the processes skip low, over the runs of a cell.
- **Two bands in an interval.**
  Between 3 and 7 processes in 10 skip low, and most runs have one that does.
- **Flat out.**
  Every process skips low in every run.
- So open question 15 is not settled by this plan: a level skips low wherever the usage outruns the sampling,
  and by the cliff only where the guard's own calls are turned off.

## Verification

Read by the owner's rule of 2026-12-03, in the [specification](../spec.md):

- A process skips low when a sample reads critical and the sample before it read normal,
  from the time the filling starts.
  Where the watcher was late by an interval or more since the sample before,
  the change is unobserved and counts as neither.
- A run skips low when a process of it does.
  No run of any cell skips low: open question 15 is settled.
  Any run that does: a plan of its own measures a remedy.
- A run counts where no process was killed and every process reached critical.
- A run of the cliff with `WithoutFreeOSMemory` counts where the free heap, at the sample of the cliff,
  was at least the budget of the sample before.
  With the guard's calls, whether the free heap was returned before the filling started is reported for each run.
- A paced run of `speed` counts at its rate where the process wrote within a tenth of it; otherwise at the rate it wrote.
- The time from the first sample at low to the first at critical is reported for every cell.

## Outcome

Measured as planned; the [report](../research/2026-12-04-level-that-skips-low.md) has the figures.
All 200 runs count: no process was killed and no change of level was unobserved.

- **Open question 15 stays open: a level skips low.**
  By the owner's rule a plan of its own measures a remedy; it is not yet written.
- The cliff: with `WithoutFreeOSMemory` the process that held the free heap skipped low in 20 of 20 runs.
  With the guard's calls, the default, the free heap was returned before the others filled,
  and no process skipped low in 20.
- The speed: at two bands in an interval and flat out, a process skipped low in 80 of 80 runs;
  at one band and at half of one, in none of 80.
- Predictions that were wrong: 3 to 7 processes in 10 at two bands, where 10 in 10 skipped with 3 processes
  and 7.8 and 9.8 in 10 with 10;
  every process flat out, where 86 and 90 of 100 did with 10 processes;
  two samples at low at half a band, where 5 of 30 processes on 5.4 had one.
- Not foreseen: the samples of every paced run fell at one place in the interval,
  since the processes start together and the filling starts a whole number of intervals in.
  The counts at one band and at two are what that place gives, not how often a level skips at those rates.
- Read from the code and not measured: a free heap a little smaller than the budget is returned by the net alone,
  once no collection has completed for 30 s or more, and until then leaves a band as narrow as the difference.
- The filling of `speed` left the budgets 41 to 47 MiB under 0, not about 24 as the scope says.
- The design and the README carry the result.
