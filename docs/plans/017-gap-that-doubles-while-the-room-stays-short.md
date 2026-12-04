# 017 — A gap between the guard's calls that doubles while the room stays short

- Status: todo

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

- [ ] The variant, in a worktree, with unit tests for the doubling and for what returns it; tagged `exp/<date>-gap`.
- [ ] The cells: `herd` in runs of 300 s with a control paced for each build;
      a cell of waiters that follow one another; a cell of two bursts with a quiet time between.
- [ ] A calibration: each cell once on each kernel, on both builds.
- [ ] Predictions, written before the runs.
- [ ] The cost: with 3 processes, 6 runs of today's build, of the ceiling of 30 s and of the control of each;
      with 10, 4 runs of today's build, of each ceiling and of the control of each;
      on both target kernels, the host's load logged beside every run.
- [ ] What must not get worse: the cells above, on both builds, on both target kernels.
- [ ] The report, and the design brought up to date.

## Verification

- **The cost**, by the aims of the [specification](../spec.md):
  the processor time of the scope with guards less that of its control,
  at most 2% of the CPU limit over the run with 3 processes and 5% with 10,
  and a costliest 10 s no more than the aim above the control's.
  Every run counts; plan 014 left out the runs where under 9 calls in 10 helped, and this plan does not.
  The cost is also read from 120 s into the run on, once the gap has grown, and both are reported;
  the verdict is on the whole run.
- A run counts where no process was killed and the host took under 100 ms of steal time in 10 s.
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
