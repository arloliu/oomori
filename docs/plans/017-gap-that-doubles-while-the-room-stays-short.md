# 017 — A gap between the guard's calls that doubles while the room stays short

- Status: done

## Goal

Measure a cap on the guard's own calls to return memory,
for open question 19 of the [design](../design.md#open-questions).
The gap between two calls grows only while they do not help,
so processes that allocate and drop at the margin, whose calls help every time, call at the least gap:
once in 1.4 to 1.9 s each with 3 processes, for 12.8% to 17.3% of the CPU limit where the aim is 2%,
and 21.9% to 29.7% with 10 under 300 millicores where the aim is 5%
([plan 014](014-calls-that-help-under-stress.md)).

The variant, by the owner's choice of 2026-12-04:
the gap doubles after each call the guard makes on its own while the room stays short, helped or not,
as the net's wait does, and a waiting `Reserve` is under it like the rest.

The plan measures the variant; whether it is adopted is the owner's decision on the report.

## Scope

By the arithmetic, to be checked:
at 76 to 88 ms for a call with 3 processes and 25 to 38 ms with 10 ([plan 014](014-calls-that-help-under-stress.md)),
a call every 30 s in each process takes 0.8% to 0.9% of the CPU limit in the normal case,
and 2.8% to 4.2% in the stress test.
Guards whose heaps are all live, which call next to never, took 0.7% to 0.9% and 2.0% to 2.4%
([plan 011](011-net-calls-and-reclaim-gap.md)).
Together that is 1.5% to 1.8% against the aim of 2%, and 4.8% to 6.6% against the aim of 5%,
before the calls made while the gap grows:
a gap that stops at 30 s is at the edge of both aims.
A call every 60 s gives 3.4% to 4.5% in the stress test.
So the gap is measured with two ceilings, 30 s and 60 s; a gap of 20 times a call, as today, reaches neither.

In scope:

- **The rule**, in a variant built only to be measured.
  - After each call the guard made on its own, for its estimate of the garbage or for the first waiter in line,
    the gap doubles: from 20 times the call, up to a ceiling.
    The ceiling is 30 s, the most the gap grows to today, and in a second build 60 s.
  - It returns to what it is today once no sample has been short for as long as the gap is:
    short of the estimated garbage, or with a waiter that has waited two samples.
    The first sample that is not short does not return it:
    after a call that helped the estimate is next to nothing,
    so by the arithmetic that would undo the doubling after every call and change nothing.
    The net's test, short of every heap object and the free heap, does not return it either:
    a process whose heap is larger than its budget is always short by it,
    and its gap would stay at the ceiling for good after one episode.
  - A call that did not help doubles the gap as it does today; the longer of the two gaps holds.
  - `Reclaim` is not under it: a call that a `Reclaim` asks for is held as today, and does not double the gap.
    So a process that calls `Reclaim` at every refusal is not bounded by the cap;
    the documentation already says that `Reclaim` is for a process that has shed.
  - A guard does not know how many processes share its container, so the rule is for one guard,
    and it is judged in the design envelope, with 3 processes and with 10.
- **The cost**, the cells `herd` of plan 014 within the bound, with 3 processes and with 10, in runs of 300 s:
  with 3 processes the gap reaches 30 s after about 5 calls, near 50 s into a run.
  Today's build and the variant with a ceiling of 30 s alternate; with 10 processes the ceiling of 60 s as well.
  Each has its own control without a guard, paced to what its own processes were admitted:
  a variant that admits less does less work, and its cost is read against that work.
- **What the variant takes away**, read beside the cost in the same runs:
  the volume admitted, the refusals, and the longest time a process went without an admission.
- **What must not get worse**, each on today's build and on the variant:
  - a waiting `Reserve`:
    the first waiter after a time with room, and waiters that follow one another while the room stays short;
  - a second burst after a quiet time: a process held at the margin until its gap is at the ceiling,
    then quiet for less than the gap and for more than it, then at the margin again;
    how soon the guard calls in the second burst;
  - a cache dropped whole with no call to `Reclaim`, the cells `drop` of [plan 011](011-net-calls-and-reclaim-gap.md)
    and `droplate` of [plan 016](016-what-is-seen-after-a-drop.md);
  - `Reclaim` after a shed, the cell `reclaim` of [plan 009](009-pressure-level-and-reclaim.md);
  - the free heap returned before the container fills, the cell `cliff` of [plan 015](015-level-that-skips-low.md)
    with the guard's calls on, which rested on a prompt call.

Out of scope:

- A rule that reads the CPU limit of the cgroup, or that counts the processes of the container.
- A larger fixed factor in place of the doubling.
- More processes than 10, and a CPU limit under 300 millicores.
- What is admitted when room opens after a pause: settled as not built, open question 20.

## Steps

- [x] The variant, in a worktree, with unit tests for the doubling and for what returns it; tagged `exp/2026-12-04-gap`.
- [x] The cells: `herd` in runs of 300 s with a control paced for each build;
      a cell of waiters that follow one another; a cell of two bursts with a quiet time between.
      Added on the calibration: a second control that waits as a refused caller does, a cell `herdidle` of that wait alone,
      and a cell `gapdrop` of a cache dropped while the gap is at its ceiling.
- [x] A calibration: each cell once on each kernel, on both builds.
- [x] Predictions, written before the runs.
- [x] The cost: with 3 processes, 3 runs of today's build, of the ceiling of 30 s and of the two controls of each;
      with 10, 2 runs of today's build, of each ceiling and of the two controls of each; `herdidle` once;
      on both target kernels, the host's load logged beside every run.
      The runs are fewer than the 6 and 4 first planned, by the owner's choice of 2026-12-04, for the time they take.
- [x] What must not get worse, on both target kernels:
      the cells of this plan once more on both builds, after the one run of the calibration;
      the cells of earlier plans once on the variant under a ceiling of 30 s, read against their reports.
      One run where 2 were planned, by the owner's choice of 2026-12-04, once the cost on 6.8 was in.
- [x] The report, and the design brought up to date.

## Calibration

Each cell once on each kernel, with the rule off and under each ceiling.
These are not results.

- **The rule as built.**
  The gap of the guard's own calls is kept beside today's gap,
  and a call of the guard's own waits for the longer of the two.
  The net's call is not under it and does not double it, and neither does a call that `Reclaim` asked for.
  The ceiling is read from an environment variable;
  without it the rule is off, and the tests of today's rule pass unchanged.
  So today's build, in every run of this plan, is the variant's binary with the rule off.
  Each process prints the ceiling its guard read.
- **What the arithmetic of the scope missed.**
  A worker of the probe that is refused asks again 10 ms later.
  The 76 to 88 ms for a call, from plan 014, was the cost of a run over its calls, with that loop in it.
  Under a ceiling the processes are refused for nearly all of a run:
  57,300 times each with 3 processes, against 48,000 on today's build.
  The cell `herdidle` was added:
  the processes with no guard, which allocate nothing and wait 10 ms where a refused caller would.
  They took 3.6% of the CPU limit on 6.8 and 4.9% on 5.4 with 3 processes, and 15.5% and 21.7% with 10.
- **The cost against the control**, one pair for each.
  No process was killed.
  The pair marked with a star had 130 ms of steal time in one 10 s and would not count.

  | Kernel | Processes | Ceiling | Cost, % of the limit | Costliest 10 s | Calls by a process | MiB written | Longest without an admission |
  |--------|-----------|---------|----------------------|----------------|--------------------|-------------|------------------------------|
  | 6.8 | 3 | none | 14.1 | +20.8 | 185 to 188 | 68,887 | 2.9 to 3.5 s |
  | 6.8 | 3 | 30 s | 4.7 | +5.6 | 12 to 13 | 5,631 | 18 to 24 s |
  | 6.8 | 10 | none | 24.0 | +30.2 | 64 to 91 | 23,116 | 11 to 14 s |
  | 6.8 | 10 | 30 s | 17.8 | +23.0 | 11 to 26 | 5,139 | 21 to 29 s |
  | 6.8 | 10 | 60 s | 16.3 | +13.1 | 6 to 26 | 3,837 | 30 to 44 s |
  | 5.4 | 3 | none | 15.1 | +16.9 | 178 to 186 | 66,688 | 3.5 to 3.7 s |
  | 5.4 | 3 | 30 s | 4.8* | +7.2 | 13 to 14 | 6,051 | 19 to 23 s |
  | 5.4 | 10 | none | 27.6 | +34.2 | 61 to 130 | 23,577 | 7.7 to 10 s |
  | 5.4 | 10 | 30 s | 21.7 | +22.9 | 10 to 51 | 6,948 | 13 to 21 s |
  | 5.4 | 10 | 60 s | 21.7 | +28.5 | 7 to 26 | 4,050 | 45 to 58 s |

- **A control that waits**, added: the control once more, which waits 10 ms at a time where the control sleeps once.
  One pair on 6.8 under a ceiling of 30 s.
  It counted 175,800 waits for the 171,600 refusals of the guarded run with 3 processes, and 273,500 for 266,000 with 10,
  and wrote within 1% of what the guarded run wrote.
  A wait took 42 to 44 µs of processor time, where `herdidle` gives 62 and 47.
  The loop was 2.4% of the CPU limit with 3 processes and 12.9% with 10.
  Net of it the guards took 1.9% and 4.1%, against 4.4% and 17.0% with it,
  and the costliest 10 s was 2.0% and 6.0% above that of the control that waits.
  It was not run on 5.4, nor beside today's build, before the runs.
- **Two bursts**, one process in 512 MiB that is at the margin for 100 s, quiet for 15 s or 90 s, and at the margin again.
  Today's build called every 1.4 to 1.8 s through a burst.
  Under a ceiling of 30 s the calls of the first burst came 0.5, 1.8, 4.4, 9.5, 19.5 and 39.3 s into it,
  then 30.1 s apart,
  and the process wrote 2,600 to 3,700 MiB against 19,900 to 24,600.
  After 15 s of quiet, today's build called 0.3 s into the second burst,
  and the variant 14.6 s into it, 30.1 s after its last call.
  After 90 s, both builds called 0.1 to 0.2 s into the second burst, by the net, and the call did not help;
  neither called again for 30.1 s.
  Then today's build called every 1.7 s, and the variant after 1.7, 3.3, 6.5 and 12.9 s: its gap had returned.
  The 30 s without a call is today's rule: a call of the net that did not help takes the gap to 30 s at once.
- **A cache dropped at the ceiling**, the cell `gapdrop`, added:
  the process of the two bursts drops its live list after 100 s at the margin and asks for 300 MiB,
  with no call to `Reclaim`.
  On today's build the request was admitted 0.04 to 1.0 s after the drop;
  under a ceiling of 30 s, 29.1 to 29.9 s after it, asked by `TryReserve` or by a `Reserve` that waits.
- **Waiters that follow one another.**
  The first two requests of a run or after the quiet time fit and do not wait.
  On today's build each waiter after them waited 1.4 to 2.0 s, and one 2.9 s on 5.4.
  Under a ceiling of 30 s the waits began at 2.8 s on 5.4 and at 4.2 s twice on 6.8, then twice the last, up to 30.1 s;
  under 60 s the same up to 60.1 s, with one waiter returned by a call of the net after 33 to 41 s.
  Where the first waits were 4.2 s, one call of the run was judged not to have helped, and today's rule doubled the gap:
  a waiter granted while a call still runs allocates during it.
  After a quiet time of 150 s the gap under 60 s had not returned on 6.8:
  the waiter after it waited 17 s, where it waited 1.5 to 1.7 s on the other builds.
  The quiet time was made 200 s, and on 5.4 the waiter after it waited 1.7 to 3.3 s on every build.
  The cell was not run again on 6.8 before the runs.

## Predictions

Written after the calibration and before the runs.

- **The cost against the control, which the verdict is on.**
  Today's build takes 12% to 18% of the CPU limit with 3 processes and 21% to 31% with 10, as in plan 014.
  Under a ceiling of 30 s the guards take 3.5% to 6.5% with 3 processes and 15% to 25% with 10; under 60 s, 14% to 25%.
  Every cell is over its aim, and the costliest 10 s is over it in every cell.
  So by this reading the plan does not pass, and the ceilings are not told apart.
- **The loop of a refused caller is most of that under a ceiling.**
  A wait takes 35 to 60 µs of processor time.
  Under a ceiling the loop is 2% to 4% of the limit with 3 processes and 11% to 20% with 10;
  on today's build, 1.5% to 3.5% and 6% to 12%.
- **Net of the loop.**
  Today's build takes 10% to 15% with 3 processes and 13% to 21% with 10: over the aims by this reading too.
  Under a ceiling of 30 s the mean of a kernel is 1.2% to 2.8% with 3 processes, either side of the aim of 2%,
  and 3% to 5.5% with 10, either side of 5%; under 60 s it is 2% to 4.5%, within the aim.
  The costliest 10 s is 1% to 5% above that of the control that waits with 3 processes and 3% to 10% with 10,
  over the aim in most pairs: the calls of a run come close together at its start, while the gap is still short.
- A process calls 170 to 195 times in a run of 300 s on today's build with 3 processes and 50 to 140 times with 10;
  under a ceiling of 30 s, 11 to 16 times and 9 to 55; under 60 s, 5 to 30.
- No process is killed in any run.
- **What the variant takes away.**
  Under a ceiling of 30 s the processes write 7% to 11% of what they write on today's build with 3 processes,
  and 18% to 34% with 10; under 60 s, 13% to 21%.
  On today's build the longest time a process goes without an admission is 2.5 to 4.5 s with 3 processes
  and 6 to 15 s with 10;
  under 30 s it is 16 to 27 s and 12 to 32 s, and under 60 s, 27 to 63 s.
- **Waiters that follow one another.**
  On today's build each waits 1.2 to 2.2 s, and up to 4.5 s where a call was judged not to have helped.
  Under a ceiling the waits double from 1.3 to 4.5 s up to the ceiling;
  none is longer than 30.5 s under 30 s or 60.5 s under 60 s,
  and under 60 s one waiter in a run is returned by the net's call before the gap is over.
  After the quiet time of 200 s the first waiter that waits does so for under 4.5 s on every build: the gap has returned.
- **Two bursts.**
  After 15 s of quiet, today's build calls within 0.5 s of the second burst,
  and the variant 13 to 16 s into it, 30 s after its last call and no sooner.
  After 90 s, both builds call within 0.5 s, by the net, and the call does not help; neither calls again for 30 s.
  Then today's build calls every 1.4 to 1.9 s, and the variant at gaps that double from under 2 s.
  So the variant's first call comes as soon as today's; the 30 s that follow are today's rule and not the variant's.
- **A cache dropped at the ceiling.**
  On today's build the request is admitted within 2 s of the drop; under a ceiling of 30 s, 28 to 31 s after it.
  That is within the 45 s of the rule of 2026-12-02, and later than on today's build: the report says so.
- **The cells of earlier plans, under a ceiling of 30 s**, read as in their reports:
  a cache dropped whole is found by the net 31 to 45 s later, and a late drop within 185 s;
  `Reclaim` after a shed collects at its first call in every run;
  no process skips low in `cliff`.
  The guard's own calls are few in these cells, so the rule has little to hold.

## Verification

- **The cost**, by the aims of the [specification](../spec.md):
  the processor time of the scope with guards less that of its control,
  at most 2% of the CPU limit over the run with 3 processes and 5% with 10,
  and a costliest 10 s no more than the aim above the control's.
  Every run counts; plan 014 left out the runs where under 9 calls in 10 helped, and this plan does not.
  The cost is also read from 120 s into the run on, once the gap has grown, and both are reported;
  the verdict is on the whole run.
- A run counts where no process was killed and the host took under 100 ms of steal time in 10 s.
- **The loop of a refused caller**, a second reading beside the verdict, by a formula fixed before the runs.
  The control that waits is the control once more, paced by waits of 10 ms where the control sleeps once.
  The processor time of one wait is what it took more than the control, both scaled to the volume of the guarded run,
  over the waits it counted.
  The loop in a guarded run is that time for each of its refusals, and the cost net of the loop is the cost less it.
  The costliest 10 s is also read against the costliest of the control that waits.
  Both builds are read the same way.
  `herdidle` gives the time of a wait a second way, as a check.
  The probe's wait of 10 ms is the probe's and not a consumer's;
  which reading judges the aims is the owner's to say on the report.
- A pair that does not count is run once more after the other runs of its kernel; lost again, it is reported as lost.
  The reading net of the loop counts where the control that waits counts as well.
- **What the variant takes away** is reported, not judged by a number:
  the volume admitted against today's build, and the longest time without an admission.
  The priorities put the guard's load before the recovery and the recovery before the throughput;
  how much less admitted is acceptable is the owner's to say on the report.
- **What must not get worse.**
  - No process killed in the runs of `herd`, as in plan 014.
  - The first waiter after a time with room returns as soon as on today's build, within 1 s.
  - Waiters that follow one another: how long each waits is reported; none waits longer than the ceiling and a call.
  - After a quiet time longer than the gap, the guard calls in the second burst as soon as in the first;
    after a shorter one, no sooner than the gap allows.
  - A dropped cache is found within the times the rule of 2026-12-02 allows, as on today's build.
  - `Reclaim` collects at its first call as often as on today's build.
  - No process skips low in `cliff` with the guard's calls on.
- The plan passes where the cost is within the aims and nothing above got worse.
  Where the cost is within the aims and something got worse, the report says what, and the owner decides.
  Where the two ceilings differ in the stress test, the report puts the cost of each beside what each takes away,
  and the owner chooses.
  Where the cost is over the aim at 60 s too, the plan says by how much and open question 19 stays open.

## Outcome

Measured, with fewer runs than first planned; the [report](../research/2026-12-04-gap-that-doubles.md) has the figures.

- **By the verification above the plan does not pass.**
  Against the control, under a ceiling of 30 s,
  the guards cost 4.4% to 5.5% of the CPU limit with 3 processes against an aim of 2%,
  and 17.0% to 21.8% with 10 against an aim of 5%; under 60 s, 17.1% to 21.7%.
  The costliest 10 s was over the aim in every cell.
- **Most of that is the probe's loop.**
  Net of the callers that ask again 10 ms after a refusal, by the formula fixed before the runs,
  the mean of a kernel under 30 s was 1.4% to 2.0% with 3 processes and 3.3% to 3.6% with 10,
  and today's build 11.8% to 15.6% and 14.3% to 20.4%.
  A ceiling of 60 s cost no less.
  The costliest 10 s stayed over the aim in 8 of 10 pairs under 30 s.
- **What the variant takes away:** at the margin a process wrote 7% to 28% of what it writes on today's build.
- **What got worse, each by at most one ceiling:**
  a waiter that follows others, a second burst that begins within the gap,
  and a cache dropped with no call to `Reclaim` while the gap is at its ceiling.
  No process was killed, and the other checks were as on today's build or as in their reports.
- **The owner's choices of 2026-12-04, on the figures:**
  the cap is adopted with a ceiling of 30 s by default and an option to lower it;
  the aims for the cost judge the guards where memory is not short,
  and at the margin the guard is judged by how often it calls;
  the cost is confirmed from here on by a small fixed set of runs.
  They are in the decision log of the [specification](../spec.md).
  Open question 19 stays open until a plan of its own builds the cap; this plan adopts nothing.
- How the work differs from the plan:
  3 and 2 pairs where 6 and 4 were planned,
  and one run of each regression cell where 2 were planned, by the owner's choice;
  a second control, the cells `herdidle` and `gapdrop`, and the reading net of the loop were added on the calibration;
  the cells of earlier plans ran on the variant only.
- Predictions that were wrong, among others: the time of a wait on 5.4, 62 to 75 µs against 35 to 60;
  the calls of today's build, 161 to 209 by a process against 170 to 195;
  a waiter on 5.4 that waited 5.2 s on today's build; one `Reclaim` of 9 on 5.4 that collected at its second call;
  the time after a drop at the ceiling, which is fixed from the guard's last call and not from the drop.
- The variant is the tag `exp/2026-12-04-gap` and is not merged.
