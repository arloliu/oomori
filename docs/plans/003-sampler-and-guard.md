# 003 — Sampler, reservations and the guard's query path

- Status: todo

## Goal

A `Guard` answers `Available`, `CanAllocate` and `TryReserve` from one atomic number that a background sampler keeps current,
at a cost low enough to ask once per message.

## Scope

In scope:

- The sampler, the available amount and what is held, the states, `New`, `Close`, `Stats`.
- Reading the Go runtime through `runtime/metrics`.
- Measuring the cost of sampling and of the query path.

Out of scope:

- Choosing the default parameters and the out-of-memory experiments,
  which are in [004-oom-experiments-and-defaults.md](004-oom-experiments-and-defaults.md).

Depends on [002-cgroup-resolution-and-totals.md](002-cgroup-resolution-and-totals.md).

The rules this plan implements are in `docs/design.md`:
Reservations, Sampling and states, Large allocations, and API.
Where the design calls a rule provisional, this plan implements the provisional rule;
plan 004 may change it, and this plan's verification is then run again.

## Steps

- [ ] The available amount as one atomic number, with `TryReserve` as a single compare-and-swap,
      `Release` into a pending amount, and the sampler applying the change in budget plus what it took.
- [ ] The seams tests need: readers for the files, the mount IDs, the host and the Go runtime, and a clock.
      The unsupported mode of the guard is built on them here; plan 005 adds the readers of the other platforms.
- [ ] The sampler: one goroutine, complete samples only, a sample discarded when it took longer than the stale age,
      `/proc/self/cgroup` re-read every sample, levels resolved again on the triggers listed under Sampling and states in the design,
      and a sample failed when it would lose terms silently.
- [ ] The safety margin in whole numbers, by the design's formula.
- [ ] `New`: validation, the provisional defaults, the caller's bound from the option and the variable,
      one sample before it returns.
- [ ] The states, read as an atomic value and written under one mutex by the sampler, the watchdog and `Close`,
      in the order the design gives; the stale age and its two policies.
- [ ] The Go runtime layer as the design's formula, read on every sample.
- [ ] The slow path for a large reservation: a request to the sampler and a wait, off while the threshold is 0.
- [ ] Blocking `Reserve`, woken by each published sample and by a change to stale or closed;
      or agree with the owner to leave it out of the first release.
- [ ] Fairness of `Reserve`: one request for a tenth of the budget behind a steady stream of small ones.
- [ ] `Close`, and every row of the API table in the design.
- [ ] `Stats`.
- [ ] Sampling cost: a hierarchy five levels deep, intervals of 100 ms and 250 ms,
      reopening the files against keeping them open and using `pread`.
      Before a descriptor is kept open, check on both target kernels that `pread` returns the new value
      after the limit, the usage and `memory.stat` changed,
      and that it still reads the real file after a mount is placed over the file's name.
- [ ] Query path benchmarks: `Available`, `CanAllocate`, and `TryReserve` with `Release`, from 1 to 64 goroutines.
      Successful and rejected reservations are reported apart:
      released room returns once per interval, so a loop that mostly rejects must not pass for reservation throughput.
- [ ] Go runtime signal: the sampled `runtime/metrics` values against a synchronous `metrics.Read`,
      under bursts of allocation; the cost of `metrics.Read`.
- [ ] How often a working system goes degraded, at both intervals, over an hour of load.
      Put the result, the stale age and the default policy to the owner, and record the answer in `docs/design.md`.
- [ ] Write the research reports and update `docs/design.md`, `README.md` and `doc.go`.

## Verification

Concurrency tests place their goroutines with barriers or events, never with sleeps.

- **Admission.**
  With a sample published between a caller's load and its swap, and between two competing reservations,
  the sum admitted never exceeds the room of the budget in force when each swap succeeded.
- **Release.**
  A reservation held and not allocated across several samples stays held.
  A reservation allocated and released between two samples stays held until a sample that began after the release.
  A release just before and just after a sample starts lands in the right sample.
  A failed sample gives nothing back.
- **Samples.**
  Each required read failed in turn: nothing is published, the available amount does not rise,
  and the time of the last success does not move.
  A large reservation that arrives while a sample is running waits for the next one, which began after it arrived.
  A file removed in the middle of a sample: the sample resolves again once and reads everything anew;
  with the file gone for good it fails after that one attempt.
  A level hidden while the path is unchanged, and every level hidden: the sample fails and the available amount does not rise.
  The same when the hidden level is an own level that gave no reading, with its parent still readable.
  Two samples in a row after the leaf was hidden both fail, and the guard goes stale; restoring the level recovers it,
  with live reservations and pending releases intact.
  A tight parent hidden while another level appears, so that the count of levels is unchanged: the sample fails.
  The same with two new levels appearing, so that the count rises: the sample fails.
  A file of a level covered after the guard was created, with a second mount showing the level intact:
  the sample resolves again once and reads through the second mount, and publishes nothing from the covered file.
  This holds when the covering mount arrives just after a periodic resolution: the next sample recovers, without waiting for the periodic one.
  That is with files opened anew for each sample; if files are kept open, the next sample reads the real file through its kept descriptor,
  and the cover is found at the next resolution.
  The file covered through every candidate, with reservations live and releases pending:
  one resolution, nothing published, the pending amount and the baseline kept, and a correct recovery once a source is back.
  The process moved to a hidden leaf, samples failing, then the level made readable again:
  recovery is judged against the last successful sample, with live reservations and pending releases intact.
  A level that moves from one mount to another while every level stays visible: the sample succeeds.
  The process moved to a cgroup whose own level is hidden while the root stays readable: the sample fails.
  The same on cgroup v2 when the process started in a level without the memory controller under a limited parent: the sample fails.
  The process moved between two cgroups under one limited parent, with the parent now hidden and the new leaf shown by its own mount:
  the sample fails.
  A sample held open beyond the stale age and then finished is discarded: the guard does not turn healthy on it,
  and what it took from the pending amount goes back.
  A mount placed over the hierarchy that leaves every file readable is found within 10 samples.
- **States.**
  The first sample blocked: `New` does not return.
  The sampler stalled: the guard goes stale within one interval after the stale age, and rejects or admits by policy.
  Recovery returns it to healthy.
  The watchdog held just before it takes the mutex while a sample is published: the state stays healthy, under both policies.
  The sampler held just before it takes the mutex; `Close` started and the state seen closed; the sampler let go; `Close` returned:
  the available amount and the time of the last success are what they were before the sample began,
  and the pending amount is that plus any release made meanwhile.
  Run with nothing and with something taken by the sample.
  The sampler held after its reads, the clock moved past the stale age, the watchdog run, the sampler let go:
  the sample is discarded, what it took is pending again, and the state stays stale.
  Recovery from stale with a smaller budget: no query that sees healthy sees the old amount.
  Recovery with reservations still live and releases pending: the available amount is the new budget minus what is still held.
  Under the policy that admits, with the available amount at 0 and nothing held: requests are admitted,
  and after a release and a recovery the available amount equals the new budget.
  The process moved to another cgroup that is visible: the next sample follows it.
  That holds for a move to a sibling, to another branch, up to a parent,
  and on cgroup v2 down into a child without the memory controller,
  while levels of the branch it left disappear.
- **API.**
  Every row of the design's API table has a test: sizes of 0 and below, each named error,
  the order of the checks with the available amount at 0 in the stale and the closed state,
  a double release of one variable, release after `Close`, repeated and concurrent `Close`,
  `Close` and a change to stale each waking a blocked `Reserve`, cancellation against admission
  and during the wait for a requested sample, a margin of NaN and of 1 refused,
  default construction without options, a threshold of 0 causing no sample,
  a context already done giving `ErrClosed` when closed, `ErrStale` when stale under the default policy,
  and the context's error when healthy, degraded, stale under the policy that admits and in the unsupported mode, with no rejection counted,
  a large `Reserve` cancelled during its wait for a fresh sample counting no rejection,
  a large `Reserve` that does not fit asking for one sample and no more,
  an option bound of 2^60 + 1 refused,
  a `Reserve` that waits through three samples and is then admitted counting no rejection,
  and the unsupported mode through a fake reader, including a negative size, a bad bound in the environment and `Close` there.
- **Margin.**
  The margin is the total times the parts per million, rounded down,
  for totals of 0, 100, 524288, 1999999, 268435456 and 2^60 and fractions of 0, 0.15, 0.2, 0.29 and 0.999999.
  A fraction of 1, a negative one and NaN are refused.
- **Bound.**
  A guard given a bound never reports more room than the bound allows, whichever of the option and the variable is lower.
- **Go runtime.**
  `GOMEMLIMIT` unset: the layer has no term.
  Lowered and raised with `debug.SetMemoryLimit` while the guard runs: the next sample follows.
  Usage above the limit: the layer's headroom is 0.
- **Fast path.**
  `Available`, `CanAllocate`, `TryReserve` below the threshold and `Release` allocate nothing,
  and a counting reader shows no read from them.
  `Available` and `CanAllocate` take less than 10 ns.
- **Slow path.**
  64 goroutines that all ask before the sampler starts cause one sample.
  64 that ask while a sample is held open at a barrier cause one more after it.

- **Open questions.**
  `pread` on an open cgroup file is adopted only if it returned the new value on both target kernels.
  The questions on the cost of `memory.stat`, on fairness and on the stale age are closed in `docs/design.md`,
  the last with the owner's answer.

Starting gates, adjusted to what is measured with the reason recorded:

- The sampler uses less than 1% of one core, and one sample takes less than 1 ms.
- `TryReserve` with `Release` at 64 goroutines completes at least as many operations per second in total as at one goroutine.
- The memory the Go runtime gains between two samples, under the burst workload,
  stays below the default safety margin of 20% of the total.
  If it does not, the test is repeated at a shorter interval.
- The large request in the fairness step is admitted within 10 published samples.
  If it is not, the report says so and the owner decides between a queue and leaving `Reserve` out.
- A working system is degraded for less than 0.1% of samples.

## Outcome

Filled in when the plan is done.
