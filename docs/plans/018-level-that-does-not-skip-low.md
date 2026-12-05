# 018 — Remedies for a level that skips low

- Status: done

## Goal

Measure remedies for a level that goes from normal to critical with no sample at low between,
open question 15 of the [design](../design.md#open-questions).
[Plan 015](015-level-that-skips-low.md) found two ways and read a third from the code:

- **The speed.**
  The usage crosses the band of low between two samples.
- **The cliff.**
  A free heap larger than the budget leaves the budget in one sample, under `WithoutFreeOSMemory`.
- **A free heap a little smaller than the budget**, not measured:
  it leaves a band as narrow as the difference.

The rule of the budget was settled on 2026-12-03 and is not changed.
A remedy is in the documentation or in how the level is read, by the owner's choices of 2026-12-04:

- for the speed, no change to the code:
  the advice to do at critical what is done at low, and a band of low set by `WithLowLevel` to fit the growth;
- for the free heap, a variant in which the level is read without the free heap, measured and not adopted by this plan.

## Scope

In scope:

- **The speed, at any place in the interval.**
  The samples of plan 015 fell at one place in the interval, so its counts are not rates.
  Here each process starts after a time drawn from 0 to one interval, by `-start-after`,
  and the filling starts a time drawn the same way later:
  the guard of a process is made after its wait, so a start drawn alone leaves the process that writes at one place.
  By the arithmetic the level of one process skips low with a chance of 1 less the band divided by the growth in one interval,
  and never where the band is at least that growth, unless a sample is late.
  That is for each process: each samples at its own place, so a run in which any process skips is likelier,
  and the rows that skip are read as the share of the processes that skipped.
  The cells of `speed` of plan 015, with 3 processes sampling every 100 ms and 10 sampling every 500 ms:

  | Band of low | Growth in an interval | Band over growth | Skips, by the arithmetic |
  |---|---|---|---|
  | 10%, the default | two bands | 0.5 | half the processes |
  | 10% | one band | 1 | none but by a late sample |
  | 10% | half a band | 2 | none |
  | 20%, by `WithLowLevel` | two default bands | 1 | none but by a late sample |

- **A free heap a little smaller than the budget, as it is today.**
  The cell `cliff` of plan 015 with a free heap 22 MiB and 82 MiB under the holder's budget,
  the others filling at half a band in an interval, which alone skipped no level in plan 015;
  with the guard's calls and with `WithoutFreeOSMemory`.
  Read from the code, to be checked:
  the budget falls to the difference in one sample, and at 22 MiB the others cross what is left within the next;
  with the calls on, the guard then asks for a call, and the level comes back when the free heap is returned.
- **The level read without the free heap**, in a variant built only to be measured.
  The budget and what the guard admits stay as they are.
  The level is read from the budget as it would be with no free heap added to the room the kernel reports:
  the lesser of the kernel's room and the headroom of the Go runtime layer, less the margin.
  The headroom of the Go runtime layer still counts the free heap, as memory the runtime reuses under `GOMEMLIMIT`:
  taken out there too, a process would read critical for holding a free heap in an empty container.
  The budget adds the free heap to the kernel's room only while the Go runtime layer binds first,
  and drops it in one sample;
  the level of the variant never adds it, so it falls with the kernel's room and not by the free heap.
  Cells: `cliff` of plan 015, a free heap larger than the budget, and the two smaller ones above,
  each with the guard's calls and with `WithoutFreeOSMemory`.
- **What the variant costs**: the time a process reads low or critical while its budget is above the band.
  Read from the code, to be checked:
  under the variant a process reads critical for as long as it holds a large free heap in a container that is nearly full.
  With the guard's calls on that is until the estimate or the net asks for a call, 30 s or more for the net.
  The cells above fill straight through the band, so they bound that time by the filling.
  The cell `cliffhold` measures it: the holder with the larger of the two free heaps under its budget,
  beside two processes that stop where the kernel leaves less room than the holder's budget counts,
  and stay there for 90 s;
  with the guard's calls and without, on today's build and on the variant.
  The watcher adds up the time of the samples that read low or critical with a budget at or above the band and its hysteresis,
  which is nothing on today's build.

Out of scope:

- Sampling faster near the band: it adds load where memory is short, against the first priority.
- A change to the rule of the budget.
- A guard that returns the free heap before the cgroup binds:
  more calls, against [plan 017](017-gap-that-doubles-while-the-room-stays-short.md).

Comes after plan 017.
Where the owner adopts its variant, the cells here run on it:
the cliff with the guard's calls on rests on how soon the guard calls.

## Steps

- [x] The probe's cells: `speed` with a start drawn for each process and for the filling;
      `cliff` with a free heap of a given size.
- [x] The variant, in a worktree, with unit tests for the level beside a free heap; tagged `exp/2026-12-05-level-read`.
- [x] A calibration on 6.8: each cell once.
- [x] Predictions, written before the runs.
- [x] The runs, cut by the owner's choice of 2026-12-05 to about three hours, on 6.8:
      the speed, 60 runs of the two rows that claim no skip, a band of twice the growth and the wider band,
      and 20 of the two others, with 3 processes and with 10;
      the smaller free heaps on today's build, 5 runs of each cell;
      the variant, 5 runs of each cell; `cliffhold` twice on each build.
      On 5.4 each cell once, for the direction.
- [x] The report; the design and the README brought up to date with the advice on the band.

## Verification

- A process skips low as in plan 015: a sample reads critical and the sample before it read normal.
  A run counts where no process was killed, every process reached critical, and no change of level was unobserved.
- **The speed.**
  No sampling removes a skip at every rate, so the remedy is not that no run skips.
  It is remedied where the documentation can name a band that does not skip:
  no run of 60 skips where the band is at least twice the growth in an interval,
  which puts the rate under 5% with 95% confidence.
  The rows at a band of once the growth and of half are read against the arithmetic and reported as rates.
  The row with `WithLowLevel` says whether a wider band does what a slower growth does.
- **The smaller free heap** is a baseline: how many runs skip low, with the calls and without,
  and with the calls on, how long the level stays under normal before the free heap is returned.
- **The variant** removes the cliff where no process skips low in the 5 runs of each of its cells,
  where today's build skipped.
  Its cost is the time read at low or critical with a budget above the band, in each cell, reported beside.
- The plan does not adopt the variant.
  The report puts what it removes beside what it costs, with the guard's calls and without,
  and the owner decides: adopt it, adopt it under `WithoutFreeOSMemory` alone, or leave the cliff to the documentation.
  The godoc of the level says it is read from the budget; adopting the variant changes that sentence.
- Open question 15 is settled where the speed has its advice and the owner has decided on the variant.

### The calibration and the predictions

Written on 2026-12-05, after one run of `speedcal` and of `cliffnear` on 6.8 and before the runs.

The calibration: the one process of `speed` writes 400 MiB with 3 processes and 392 MiB with 10, as in plan 015.
The holder's budget is 583 MiB, so free heaps of 563 MiB and 503 MiB leave 20 MiB and 80 MiB under it,
and the guard made no call before the filling started.
With the guard's calls on, the holder read low for 10 ms with 3 processes, until its call returned the free heap;
with 10 the watcher, which polls every 50 ms, saw no change of level.
With `WithoutFreeOSMemory` the holder skipped low at 20 MiB, in 2 runs of 2, and read low for one sample at 80 MiB.
The budget of the others is 119 MiB before the filling with 3 processes, 17 MiB above the band.

The speed, for each process:

- Half a band in an interval: no process skips, in none of the 60 runs, with 3 processes and with 10.
- One band in an interval, with the default band and with the wider one:
  under a tenth of the processes skip, by a sample that is late.
  The two rows are compared by that bound alone, one having 20 runs and the other 60.
- Two bands in an interval: 4 to 6 processes in 10 skip,
  and a run has a skip in at least 15 of 20 with 3 processes and in at least 19 of 20 with 10.

The smaller free heaps on today's build:

- With `WithoutFreeOSMemory` and 20 MiB under the budget the holder skips low in 2 to 5 runs of 5;
  with 80 MiB it never does, and reads low for one or two samples.
- With the guard's calls on, the holder is under normal for the time of one call, under 50 ms with 3 processes,
  and with 20 MiB under the budget the sample before the call reads critical in 2 to 5 runs of 5 with 3 processes.
  With 10 processes the watcher sees it in under half the runs.
- The others never skip.

The variant:

- No holder skips low in any cell, with the calls and without.
- The time read under normal with a budget above the band, with `WithoutFreeOSMemory`:
  2.5 to 3.5 s with 3 processes and 5 to 6 s with 10 in `cliff`, where the others fill slowly;
  100 to 200 ms and 500 to 1 000 ms with 20 MiB under the budget, and at most one sample with 80 MiB.
  On today's build it is nothing in every cell.
- `cliffhold`, each of the others writing 29 MiB: on today's build the holder reads normal for the whole run.
  On the variant with `WithoutFreeOSMemory` it reads low from about 5 s to the end, 90 to 96 s;
  with the calls on, until the net's call returns the free heap, 31 to 46 s into the run, so for 26 to 42 s.

On 5.4 each cell goes the same way.

## Outcome

- **Measured** in about three hours, on 6.8 and once on 5.4
  ([report](../research/2026-12-05-remedies-for-a-level-that-skips-low.md)).
  No process was killed and every run counts.
  - **The speed**: no process of 780 skipped low in the 120 runs with a band of twice the growth in an interval,
    which is the criterion.
    With a band of once the growth 5 processes of 1 040 skipped, with every sample on time.
    The row with `WithLowLevel` ran at once the growth, and had a skip in 1 run of 60 with 3 processes and with 10:
    a wider band does what a slower growth does, and a widened band of twice the growth is inferred, not measured.
  - **The smaller free heap, as built**: under `WithoutFreeOSMemory` the holder skipped in 5 runs of 10 at 20 MiB
    and in none at 80 MiB.
    With the guard's calls the same sample is read and the level is back at normal one call later, 11 to 12 ms;
    the watcher saw one skip in 10 runs with 10 processes.
  - **The variant**: no holder skipped low in the 60 runs of its cells.
    Its holder read low while 583 MiB were available, for 37 to 38 s until the net's call with the guard's calls,
    and for the whole run of 100 s under `WithoutFreeOSMemory`;
    in `cliff` under `WithoutFreeOSMemory` it read critical for 400 to 500 ms with 582 MiB available.
- **Decided** by the owner on 2026-12-05: the variant is not adopted, and the cliff is left to the documentation.
  The design, the README and the Godoc of `WithLowLevel` have the advice:
  do at critical what is done at low, and keep the band at twice the growth in an interval or more.
  The report of plan 015 points to the new one.
  Open question 15 of the design is settled.
- **Differs from the plan**:
  - Three predictions missed.
    The skips at a band of once the growth were not by a late sample:
    the budget fell 2 to 4 MiB more than a band in an interval.
    With 3 processes and 20 MiB the calls-on runs drew starts at which the sample reads low,
    so that row shows nothing of the calls.
    The variant's time above the band was longer than predicted, being counted from the start of the process.
  - With 3 processes and 20 MiB the variant's holder was at low before the filling,
    held there by the hysteresis after a first sample that read low,
    so those 10 runs do not show a level that passes through low.
  - The variant's worktree is removed; its tag stays.
