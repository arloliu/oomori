# 003 — Sampler, reservations and the guard's query path

- Status: done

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

- [x] The available amount as one atomic number, with `TryReserve` as a single compare-and-swap,
      `Release` into a pending amount, and the sampler applying the change in budget plus what it took.
- [x] The seams tests need: readers for the files, the mount IDs, the host and the Go runtime, and a clock.
      The unsupported mode of the guard is built on them here; plan 005 adds the readers of the other platforms.
- [x] The sampler: one goroutine, complete samples only, a sample discarded when it took longer than the stale age,
      `/proc/self/cgroup` re-read every sample, levels resolved again on the triggers listed under Sampling and states in the design,
      and a sample failed when it would lose terms silently.
- [x] The safety margin in whole numbers, by the design's formula.
- [x] `New`: validation, the provisional defaults, the caller's bound from the two options and the variable,
      one sample before it returns.
- [x] The states, read as an atomic value and written under one mutex by the sampler, the watchdog and `Close`,
      in the order the design gives; the stale age and its two policies.
- [x] The Go runtime layer as the design's formula, read on every sample.
- [x] The slow path for a large reservation: a request to the sampler and a wait, off while the threshold is 0.
- [x] Blocking `Reserve`, decided by a published sample, by a change to stale or closed and by its context;
      or agree with the owner to leave it out of the first release.
- [x] Fairness of `Reserve`: one request for a tenth of the budget behind a steady stream of small ones.
      Without a line it was admitted after 12, 50, 15 and 1 published samples, so the owner chose a line for `Reserve`
      ([study](../research/2026-11-27-admission-design-alternatives.md)).
      With it, `TestReserveFairness` admits it within 3 samples of joining the line; five runs gave 2, 2, 3, 3 and 2.
- [x] `Close`, and every row of the API table in the design.
- [x] `Stats`.
- [x] Sampling cost: a hierarchy five levels deep, intervals of 100 ms and 250 ms,
      reopening the files against keeping them open and using `pread`.
      Before a descriptor is kept open, check on both target kernels that `pread` returns the new value
      after the limit, the usage and `memory.stat` changed,
      and that it still reads the real file after a mount is placed over the file's name.
      Both checks are done, and a kept descriptor passes them on 5.4 and 6.8
      ([report](../research/2026-11-26-mount-id-and-kept-descriptors.md)).
      At five levels, on the development machine, a kept descriptor took 22 µs a sample against 43 µs for a reopen,
      and a process holding only the guard 0.34% of one core at 100 ms and 0.10% at 250 ms
      ([report](../research/2026-11-27-sampler-cost-and-failures.md)).
- [x] Query path benchmarks: `Available`, `CanAllocate`, and `TryReserve` with `Release`, from 1 to 64 goroutines.
      Successful and rejected reservations are reported apart:
      released room returns once per interval, so a loop that mostly rejects must not pass for reservation throughput.
      Measured on one 32-thread development machine: `TryReserve` with `Release` at 7.5 ns an operation on one goroutine
      and 40 ns at 64, in total, so 64 goroutines complete about a fifth as many;
      padding the two numbers apart did not change it.
      The owner accepts it: one shared atomic number bounds the total
      ([study](../research/2026-11-27-admission-design-alternatives.md)).
      `Available` and `CanAllocate` take below 1 ns.
- [x] Go runtime signal: the sampled `runtime/metrics` values against a synchronous `metrics.Read`,
      under bursts of allocation; the cost of `metrics.Read`.
      The read of the three values the formula uses costs 242 ns and allocates nothing.
      With every allocation reserved first, the runtime rose at most 9.38% of the total beyond what was admitted
      between a sample and the next admission ([report](../research/2026-11-27-go-runtime-under-bursts.md)).
      The same runs found a stall of about two minutes when dropped buffers fill the budget.
      The owner chose `WithFreeOSMemory`, off by default, which brought the widest gap to about one second
      ([report](../research/2026-11-27-free-os-memory.md)).
- [x] Extend `kerneltest/probe/samplecost` before it is run on the target kernels.
      It reads cgroup v2 only; cgroup v1 needs the `memory` line of `/proc/self/cgroup`, the cgroup v1 mount that carries `memory`
      with its root field taken off the path, and the file names of cgroup v1.
      The files of a level become the list in the design, and the resolve mode compares what it reads as the design says.
      It is built outside a container and copied in, the size its freshness check writes becomes a flag,
      and it prints the controller, the levels and the files it read.
- [x] Checking the mounts once: write the observer described under Verification and run it in each environment of plan 001;
      test what a kept descriptor and a reopened file read after a mount is placed over the file or the directory;
      measure a cgroup replaced under an unchanged path;
      and repeat the cost run on both target kernels.
      Put any side effect to the owner; the design names the rule it goes back to.
      Done so far: the reads after a mount over a file and over a directory
      ([report](../research/2026-11-26-mount-id-and-kept-descriptors.md)),
      and the cost run on both target kernels ([report](../research/2026-11-26-sample-cost-target-kernels.md)).
      The observer saw no change in an hour on either kernel, in any environment
      ([report](../research/2026-11-28-mount-observer.md)).
      cgroup v1 lets a cgroup be renamed and a guard then reads the old one through what it keeps;
      cgroup v2 refuses the rename ([report](../research/2026-11-28-cgroup-replaced-under-path.md)).
      Put to the owner: the renamed cgroup on cgroup v1, which the owner had closed:
      each sample on cgroup v1 requires `tasks` of the process's own level to list the main thread
      ([report](../research/2026-11-28-guard-follows-a-renamed-cgroup.md));
      and the super options of the cgroup2 superblock changed by a mount of cgroup2 elsewhere on the machine,
      whose answer is pending.
- [x] On both target kernels, with oomori's own resolver, the three rules of the resolution that only unit tests cover
      ([report](../research/2026-11-26-resolver-under-real-mounts.md), under Limits):
      a candidate moved or unmounted while the resolver walks,
      so that its entry in the second read of `mountinfo` is changed or missing;
      a mount unmounted while a directory on it is open, to see whether its mount ID can go to another mount;
      and a mount ID that cannot be read.
      Each needs a way to hold the resolver between two steps or to take a file of `/proc` away.
      When one cannot be produced on a real kernel, say so in the report and leave the rule labelled unverified.
      Each was produced and each rule held on both kernels
      ([report](../research/2026-11-28-resolver-held-between-steps.md)).
- [x] How often a working system goes degraded, at both intervals, over an hour of load.
      Put the result and the stale age to the owner, and record the answer in `docs/design.md`.
      The default policy is decided: a stale guard rejects.
      No sample failed in an hour at either interval, on the development machine
      ([report](../research/2026-11-27-sampler-cost-and-failures.md)) and on both target kernels
      ([report](../research/2026-11-27-guard-on-target-kernels.md)).
      The owner kept the stale age at 10 intervals, recorded in `docs/design.md`.
- [x] Write the research reports and update `docs/design.md`, `README.md` and `doc.go`.
      `README.md` and `doc.go` name no blind spot and point to the design, so neither changed for these reports.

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
  A buffer reserved, filled and released between two samples: the available amount falls by its size once, never twice.
  A buffer filled before a sample starts and released after it started:
  that sample counts it twice, and the next gives the size back.
  A buffer filled across several samples, released while a sample is in flight, with the next sample failing:
  the amount stays held until a successful sample that began after the release.
- **Samples.**
  Each required read failed in turn: nothing is published, the available amount does not rise,
  and the time of the last success does not move.
  A large reservation that arrives while a sample is running waits for the next one, which began after it arrived.
  A file removed in the middle of a sample: the sample resolves again once and reads everything anew;
  with the file gone for good it fails after that one attempt.
  The loss rule is judged when the levels are resolved again, so each case of it below starts from a changed path or a failed read.
  A level of the baseline no longer shown, and no level shown: the sample fails and the available amount does not rise.
  The same when the hidden level is an own level that gave no reading, with its parent still readable.
  Two samples in a row after the leaf was hidden both fail, and the guard goes stale; restoring the level recovers it,
  with live reservations and pending releases intact.
  A tight parent hidden while another level appears, so that the count of levels is unchanged: the sample fails.
  The same with two new levels appearing, so that the count rises: the sample fails.
  A file of a level that can no longer be read through any candidate, with reservations live and releases pending:
  one resolution, nothing published, the pending amount and the baseline kept, and a correct recovery once a source is back.
  After a successful sample, a sample whose path is unchanged and whose reads succeed resolves nothing and reads no mount ID.
  One read failed once, with a level of the baseline hidden and every other read succeeding from then on:
  every following sample resolves again and fails, the guard goes stale, and it recovers when the level is shown again,
  with the pending amount kept.
  The same with every level hidden.
  A failed sample installs nothing: the sample after it reads through no descriptor of the failed resolution.
  A sample that resolved and then failed on a host or Go runtime read, or finished past the stale age, installs nothing either,
  keeps the baseline and gives back what it took from the pending amount.
  `/proc/self/cgroup` unreadable for one sample, then readable: that sample fails without resolving again,
  what is installed stays, and the next sample succeeds without resolving again.
  A guard with no visible level has a resolution installed all the same: its next sample does not read `mountinfo`.
  The process moved to a hidden leaf, samples failing, then the level made readable again:
  recovery is judged against the last successful sample, with live reservations and pending releases intact.
  A level that moves from one mount to another while every level stays visible: the sample succeeds.
  The process moved to a cgroup whose own level is hidden while the root stays readable: the sample fails.
  The same on cgroup v2 when the process started in a level without the memory controller under a limited parent: the sample fails.
  The process moved between two cgroups under one limited parent, with the parent now hidden and the new leaf shown by its own mount:
  the sample fails.
  A sample held open beyond the stale age and then finished is discarded: the guard does not turn healthy on it,
  and what it took from the pending amount goes back.
- **Resolution rules left unmeasured.**
  On both target kernels, with a candidate moved to another mount point, and with one unmounted,
  after the walk and before the second read of `mountinfo`:
  the resolution fails, and neither function returns the host terms alone.
  A mount merely added over a candidate in that window leaves the candidate's entry as it was and is a different case:
  record what the resolution returns then, without a pass condition.
  With a mount unmounted while the resolver holds a directory on it open, and new mounts made afterwards:
  no new mount is reported with that mount ID while the directory stays open.
  With the mount ID of an open directory unreadable: the resolution fails.
  Each of the three has a measured answer in `docs/design.md`, or is recorded there as not producible on a real kernel.
- **Checking the mounts once.**
  This is the owner's direction and provisional; a side effect below sends the design back to checking on every sample.
  In each environment of plan 001, on both target kernels, an observer runs in a process for an hour,
  while the container is entered with `exec`, its limit is changed,
  a second container of the same pod or project is restarted and, on the node, systemd is reloaded.
  At every sampling interval it reads `mountinfo` and compares every entry, of any filesystem type,
  whose mount point is a cgroup mount point or below one;
  and it walks each level again by path and opens each file anew,
  comparing the mount ID, device and inode with those of the descriptors it kept from the start.
  A control comes first: a mount placed from the node over one cgroup file, and one over the mount point,
  each for 500 ms and each for less than one interval, then removed.
  The observer must record the 500 ms ones; what it does with the shorter ones is its limit, and the report states it.
  Pass: the control is recorded, and no observation in the hour differs from the first.
  The report then says that no change was observed under these operations at this interval, and no more than that.
  Any difference is a side effect, and is put to the owner with what caused it.
  With a mount placed over a level's file after the guard started: a kept descriptor still reads the real file,
  and a guard that reopens its files reads the covering one.
  With a mount placed over a level's directory: both still read the real files, and the next resolution fails the loss rule.
  A cgroup v1 directory renamed, a new one made under its name and the process moved into it, between two samples;
  and on both versions a cgroup removed and made again:
  the test records, for files reopened and for files kept, whether a sample fails, follows the new cgroup or reads the old one.
  Reading the old one is the named blind spot; the test records it, and the result is put to the owner.
  The cost run of the extended `kerneltest/probe/samplecost` is repeated on both target kernels,
  inside a container and on a node with at least 1000 lines of `mountinfo`.
  On 5.4 it must read the cgroup v1 memory hierarchy; a run that read no level is a failure.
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
  The process moved to another cgroup that is visible, under another path: the next sample follows it.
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
  A guard given a bound never reports more room than the bound allows, whichever of the options and the variable is lowest.
  `WithMemoryLimitString` reads a size by the size parser of plan 002, with its cases, and not by the variable's rule for empty:
  a size that does not parse, an empty string or 0 is an error from `New`, whether the variable is unset, empty or valid.
  An empty variable with no option gives no bound, and a valid string option applies beside an empty variable.
  `WithMemoryLimit` and `WithMemoryLimitString` together give the lower bound in either order,
  and one valid option beside one invalid one is an error.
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
  Adjusted by the owner: 40 ns an operation at 64 goroutines, on one development machine, is accepted.
- The memory the Go runtime gains between two samples, under the burst workload,
  stays below the default safety margin of 20% of the total.
  If it does not, the test is repeated at a shorter interval.
- The large request in the fairness step is admitted within 10 published samples.
  If it is not, the report says so and the owner decides between a queue and leaving `Reserve` out.
- A working system is degraded for less than 0.1% of samples.

## Outcome

Built: the guard of `docs/design.md`, from `New` to `Close`:
one atomic available amount behind `Available`, `CanAllocate` and `TryReserve`;
a sampler that reads the cgroup levels, the machine and the Go runtime and publishes complete samples only;
the states and the stale policy; `Reserve`, its line and its slow path for a large size; `Stats`;
and `WithFreeOSMemory`, whose calls are spaced by what the last one did.
The probes `kerneltest/probe/guard` and `kerneltest/probe/samplecost` measure it, on the development machine and on both guests.

Research files:

- [sample cost by the level of checking](../research/2026-11-26-sample-cost-by-check-level.md) and
  [on the target kernels](../research/2026-11-26-sample-cost-target-kernels.md):
  checking the mounts once costs about half the stricter rule, and cost does not decide.
- [the mount ID and kept descriptors](../research/2026-11-26-mount-id-and-kept-descriptors.md):
  what a kept descriptor and a reopened file read under a mount placed later.
- [the sampler's cost and failures](../research/2026-11-27-sampler-cost-and-failures.md),
  [the interval](../research/2026-11-27-sampling-interval-cost.md) and
  [the guard on the target kernels](../research/2026-11-27-guard-on-target-kernels.md):
  no sample failed in an hour of load; the owner kept 100 ms and a stale age of 10 intervals.
- [the Go runtime under bursts](../research/2026-11-27-go-runtime-under-bursts.md),
  [`debug.FreeOSMemory`](../research/2026-11-27-free-os-memory.md) and
  [over a large heap](../research/2026-11-27-free-os-memory-large-heap.md):
  dropped buffers stall a waiting `Reserve` for about two minutes, which `WithFreeOSMemory` ends.
- [admission design alternatives](../research/2026-11-27-admission-design-alternatives.md).
- [the resolver held between its steps](../research/2026-11-28-resolver-held-between-steps.md):
  the three rules that rested on unit tests hold on both kernels.
- [the mount observer](../research/2026-11-28-mount-observer.md):
  no change of the cgroup mounts in an hour of operations in any environment, so checking once stays.
- [a cgroup replaced under its path](../research/2026-11-28-cgroup-replaced-under-path.md),
  [the guard following it](../research/2026-11-28-guard-follows-a-renamed-cgroup.md) and
  [the cgroup2 options during the walk](../research/2026-11-28-cgroup2-options-during-the-walk.md).
- [the guard on the target kernels again](../research/2026-11-28-guard-reruns-on-target-kernels.md):
  the spacing of the calls, five levels and the cost on both guests.

How it differs from the plan:

- Two side effects of checking the mounts once were found and closed by the owner's decisions:
  on cgroup v1 each sample checks that `tasks` of the process's own level still lists the main thread,
  and on cgroup v2 the options of the file system are left out of the second read of `mountinfo`.
- `Unlimited`, a guard that admits every request, was added on the first user's review of the API;
  that review also put the multi-process case, the stale policy of a pipeline
  and how the margin stacks with a `GOMEMLIMIT` ratio into the documentation.
- The owner decided against a default guard for the process.
- Large live heaps on the guests were deferred to plan 004 by the owner.
