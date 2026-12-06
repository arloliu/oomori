# oomori specification

This document states what oomori must do.
It changes only when the repository owner decides something;
every such decision is listed in the [decision log](#decision-log).
How the requirements are met is in [design.md](design.md).

## Purpose

oomori is a Go library that provides a runtime memory guard.
The guard tells a process, at run time and at very low cost, that memory is running short,
early enough for the process to shed on its own: drop a cache, drop queued data, refuse work.
Once the process has shed, the guard shows the room that came back, so that the work goes on.

A process asks whether an allocation of a given size is safe to make, and reads a pressure level.
It may also reserve a size before allocating.

The guard is a hint, not a defence.
It lowers the chance of an out-of-memory kill and does not guarantee that one never happens:
allocations the guard is not asked about, other processes and kernel memory can all exceed its estimate.
It must not make a tight moment worse:
what it does when memory is short is bounded, so that a shortage does not turn into a spiral of collections and pauses.

Where these aims conflict, the earlier one wins:

1. The guard adds no load.
2. The signal comes early.
3. Recovery after shedding is fast.
4. Throughput near the limit, and the kill rate.

## Target environments

Both production environments have equal weight.

| Environment | cgroup | Kernel |
|---|---|---|
| Ubuntu 20.04 as a Kubernetes v1.23 node | v1 | 5.4 |
| Ubuntu 24.04 as a Kubernetes v1.31 node | v2 | 6.8 (the release kernel; the version on the actual nodes is not confirmed) |

These two are what is tested first.
Requirement 10 extends support to every other container environment on Linux.

Windows and macOS are development machines, not production targets.
On them oomori reads host memory only,
and that code is verified by compilation and by tests on fixtures;
on macOS and Windows the tests of every change also run it.
On any other platform the package compiles and the functions return `errors.ErrUnsupported`;
the guard admits every request and says so in its statistics.

## Design envelope

The deployment default of the first consumer gives the sizes the design is measured against;
whether production overrides it is not confirmed.

| Case | Guarded processes in one container | CPU limit | Memory limit | Sampling interval |
|---|---|---|---|---|
| Normal | 2 to 3 | 1 core | 1 GiB | 100 ms |
| Stress test | 10 | 300 millicores | not fixed | 500 ms |

The stress test is a case the design must survive, not a deployment that is known to run.

The memory the first consumer can shed is queued data, which builds up only while a link to another system is down.
It asks before it queues and neither reserves nor waits;
on a refusal it drops its oldest queued data and asks again at once.

## Requirements

1. **Queries are cheap.**
   Callers ask at high frequency, often once per message they handle.
   A query reads an in-memory value that a background sampler refreshes; it never reads a file or makes a system call.
   The one exception is the re-read for a large allocation listed under the starting parameters,
   which a reservation may take and a plain query never does.
2. **Reservations.**
   A caller can reserve a size before allocating and release it afterwards,
   so that concurrent callers do not all pass against the same snapshot.
   Reservation is non-blocking by default.
   The form that waits for room is kept as it is:
   no new work goes into it, and the acceptance criteria do not measure it.
3. **cgroup v1 and v2, both fully supported.**
   One cgroup v1 configuration is refused with an error instead: hierarchical accounting switched off,
   which the kernel has deprecated and no target environment uses.
4. **Limits come from the whole cgroup hierarchy, not the leaf alone.**
   The room left is computed at every level the process can see, and the level with the least room decides.
   Where an ancestor is not visible, oomori uses whatever signal the kernel still provides.
   Under systemd this covers the service and its parent slices.
5. **Page cache does not count as used memory.**
   Usage is the working set: usage minus inactive file pages.
6. **Total memory function.**
   It returns the most memory the process can use:
   the cgroup limit when one applies, otherwise the memory of the machine.
   On a machine with 8 GB where the process is limited to 2 GiB, it returns 2 GiB.
   It can serve directly as the limit source of `automemlimit/memlimit`.
7. **Available memory function.**
   It returns how much memory is left right now, from the same readings and by the same rules as the guard,
   before the guard subtracts its safety margin, the Go runtime limit and what is reserved.
   It needs no guard to be created first.
   It does not include the Go runtime limit and takes no option to include it.
8. **Testable on real kernels.**
   Both cgroup versions are tested on the target kernels in a virtual machine or a container.
9. **Pure Go as far as possible; no cgo.**
10. **Any container environment.**
    oomori works however the process was started:
    directly on a host, as a systemd service, in a Docker or Podman container, or in a Kubernetes pod,
    with any container runtime and either cgroup driver.
    It assumes no particular layout of the hierarchy and no particular configuration of the node.
    Where a limit that applies to the process cannot be read from inside its container,
    oomori offers an optional safe path for it,
    and the documentation names the case and says how to use that path.
11. **The guard adds no load.**
    What the guard costs, its sampling and the collections it forces, is measured against the design envelope
    and reported as a share of the CPU limit.
    What the guard does on its own when memory is short is spaced out,
    and becomes rarer while memory stays short, whether or not it helps:
    the gap between two of its own calls to return memory grows to a ceiling,
    30 seconds unless the caller sets it lower.
12. **A pressure level.**
    The guard reports a level of three steps: normal, low and critical.
    Critical means the budget is used up; low means it is under a threshold.
    The caller can set the thresholds.
    Reading the level costs what a query costs.
    The guard does not push the level, through a callback or a channel,
    so a process that holds memory it could shed while it makes no query reads the level in a loop of its own.
    A guard that cannot sample is not critical for that reason; it says that it cannot sample.
13. **Reclaiming after shedding.**
    A process that has shed can ask the guard to collect and to return the memory to the system.
    The call waits for the collection and for a sample taken after it, and ends with its context.
    It reports the room there is, whether it collected, and when to ask again.
    The guard limits how often it collects:
    a call inside that limit does not collect, and the guard makes up for it once when the limit allows.
    This call is not a query; requirement 1 and the rule against collections on the query path do not cover it.

## Acceptance

Each of these is measured on both target kernels and reported.
None is a guarantee, and the plan that measures one states its sizes and rates.

1. **Cost.**
   In the stress test of the design envelope, with heaps that are all live,
   the processor time the guards take, as a share of the CPU limit:
   the time with guards less the time of the same processes without one.
   The aim is at most 5% over the run, and 2% in the normal case,
   and a costliest 10 s no more than the aim above the costliest 10 s without a guard.
   The time the container was throttled and the pauses of the collector are reported beside it.
   Where the processes are held at the margin and the guards' calls return memory, these aims do not judge the guards:
   there the guard is judged by how often each process calls, which the ceiling of requirement 11 bounds;
   the processor time is reported, and the costliest 10 s is not judged.
2. **Lead time.**
   The time from the level low to the first refused request, at stated request sizes and rates of growth.
3. **Recovery.**
   After a drop and a call to reclaim that collected: whether the sample after it reports the room,
   and how long the call held its caller, over a heap of bytes and over one rich in pointers.
4. **Kills.**
   The kill rate of the existing runs is no worse after a change to a rule than before it:
   20 runs on each kernel for each change, and 59 before the first release,
   since 59 runs without a kill put the rate under 5% with 95% confidence.
   The runs include the configuration of the first consumer:
   queries without reservations, and `GOMEMLIMIT` at 90% of the limit in each of 2 processes.

## Non-goals

- A guarantee that the process is never killed for lack of memory.
- Triggering garbage collection on the query path.
  The call of requirement 13 is not on that path.
- Setting `GOMEMLIMIT`.
  That is left to `automemlimit/memlimit`;
  oomori supplies the total memory function it needs and only reads the current limit.
- Coordinating reservations or shedding across processes.
  Each process has its own guard, and guards in the same cgroup do not see each other's reservations.
  Each process sheds its own memory by its own level.
- Pushing the pressure level to the caller.
- Using `go:linkname` to read Go runtime internals.
- On Windows and macOS: detecting container or job limits and running out-of-memory experiments.

## Starting parameters

These are starting points given by the owner, to be tuned by measurement.
The plans in [plans/](plans/) that tune them say which value each experiment settles.

| Topic | Starting point |
|---|---|
| Sampling interval | 100–250 ms |
| Query path | atomic snapshot plus compare-and-swap |
| `GOMEMLIMIT` | set by the caller through `memlimit`; the documented recommendation starts at 75–85% of the total memory function's result |
| Safety margin | 15–20% |
| Reservation | non-blocking by default |
| Large allocation | re-read the cgroup status when the size is above a threshold |
| Garbage collection | never triggered on the query path |
| Level low | the budget is under 10% of the total |
| Hysteresis of the level | 2% of the total |

## Failure modes this library exists to avoid

The implementation that oomori replaces in its first consumer showed these defects.
Each one is a requirement stated as its negation.

- On cgroup v2 it read only the leaf,
  so a leaf without a limit fell back to the memory of the machine and a limit on a parent slice was ignored.
- On cgroup v1 it read a fixed directory instead of resolving the cgroup of the process, and did not recognise the "no limit" value.
- It compared a per-process limit with the usage of the whole cgroup, so the margin it had was accidental.
- It set `GOMEMLIMIT` on every refresh and as a side effect of being imported.
- It refreshed every 30 seconds, so allocations made in between were invisible.
- It checked without reserving, so concurrent callers all passed against the same number.
- Its paths were fixed, so it could not be tested against a fixture tree.
- Before a fix, it counted page cache as used memory and rejected requests while memory was in fact available.

The first consumer calls the guard once per message on its hot path, and runs a second process with its own guard in the same cgroup.

## Decision log

| Date | Decision | Reason |
|---|---|---|
| 2026-11-24 | The library is a separate repository, module path `github.com/arloliu/oomori`. | Owner's choice. |
| 2026-11-25 | cgroup v1 and v2 are both fully supported. | Both production environments are in use; this replaces the earlier answer that v1 was the primary target. |
| 2026-11-25 | oomori does not set `GOMEMLIMIT`; it provides a cgroup-aware total memory function instead. | Setting the limit is already done well by `automemlimit/memlimit`, which accepts a custom limit source. |
| 2026-11-25 | No reservation coordination across processes. | The sampled cgroup usage plus the safety margin is expected to cover it; an experiment checks that. |
| 2026-11-25 | No `go:linkname`. | It forces a link flag on every user and a per-Go-version audit of runtime internals. |
| 2026-11-25 | Linux is the target; Windows and macOS keep a host memory reader, verified without execution. | The development environment can cross-compile for them but cannot run them. |
| 2026-11-25 | "Available memory" in the total memory function means the total the process can use; the amount left is a separate function. | Both are needed, and the guard computes the second one anyway. |
| 2026-11-25 | The available memory function excludes the Go runtime limit and has no option for it. | How the Go runtime layer should be judged is still open, the limit is a soft one, and no caller needs the combined number without a guard. |
| 2026-11-25 | macOS reads host memory through `shirou/gopsutil`, imported only in files built for macOS. | Reading available memory needs a Mach call the standard library does not wrap; a Linux build neither compiles nor downloads the dependency. |
| 2026-11-25 | The behaviour of the latest `automemlimit` release is compared with the older ones on real kernels. | The first consumer has to choose a version, and the comparison shows what the total memory function still adds. |
| 2026-11-25 | Tracked documents are in English and never name the first consumer. | Repository rule on language and on sensitive data. |
| 2026-11-25 | Apache License 2.0. | Owner's choice. |
| 2026-11-25 | The design keeps an optional safe path for a pod that has no memory limit. | Production pods set a limit, so the common case needs nothing; without one, on cgroup v2, a limit on an ancestor cannot be read from inside the container. |
| 2026-11-25 | The optional safe path is an upper bound that the caller supplies, in two forms: an option when a guard is created, and an environment variable. | Owner's choice. |
| 2026-11-25 | Requirement 1 names the large-allocation re-read as its one exception, and requirement 7 says "the same readings" where it said "the same number". | Decided in review, which the owner delegated: both pairs of statements already stood side by side and disagreed in wording only. |
| 2026-11-25 | cgroup v1 with hierarchical accounting switched off (`memory.use_hierarchy` of 0) is refused with an error. | Decided in review, which the owner delegated: nothing measured how limits combine there, and refusing is safer than computing from a guess. |
| 2026-11-25 | oomori supports any container environment — Docker, Podman, Kubernetes — rather than one known node configuration. | How production nodes are configured, for example whether they reserve memory, is not known in advance, and a library must not depend on it. |
| 2026-11-26 | The mounts of the cgroup hierarchy are checked once, when the levels are resolved, not on every sample. This is a direction, not a final decision. | Owner's direction: inside a pod the mounts are not expected to change after start. It needs tests and experiments, and goes back to checking on every sample if they show a side effect. The cost was measured and does not decide. |
| 2026-11-26 | The upper bound supplied by the caller accepts a size with a unit, such as `512Mi` or `512MiB`, without regard to case. A unit without `i` is a power of 1000, a fraction is an error, and an option takes the size as a string beside the one that takes bytes. | Owner's choice. Kubernetes and Docker read `M` differently, and the smaller reading is the safe one for an upper bound. |
| 2026-11-26 | An empty string given to the option that takes a size as a string is an error. | Owner's choice: an option that was passed never means "no bound", so an empty configuration value is noticed. |
| 2026-11-26 | A guard whose snapshot is stale rejects by default; admitting is the other policy. | Owner's choice. What makes a guard stale, a stalled sampler or reads that keep failing, mostly comes with a shortage of processor time or memory. |
| 2026-11-26 | The usual allocation of the first consumer is a large buffer that is filled straight after it is allocated. | Owner's statement; the documentation leads with releasing a reservation after the fill. |
| 2026-11-27 | `memory.high` does not count as a limit. | Owner's choice. |
| 2026-11-27 | Swap does not count as available memory. | Owner's choice. |
| 2026-11-27 | A `Reserve` that does not fit gets its room before long: a published sample hands the room it gives back to the waiters before other callers see it. Every blocking wait of `Reserve` ends with its context. | Owner's choice: a caller should not stay stuck for long, and when it cannot get room the memory is usually near its limit. How the waiters are ordered is in `docs/design.md`. |
| 2026-11-27 | `TryReserve` never waits; the fresh sample for a large size is taken by `Reserve` only. | Owner's choice: a wait belongs to the call that takes a context. |
| 2026-11-27 | `New` and `Close` take no context. `New` waits for its first sample and `Close` for the sampler, so a read of a kernel file that never returns holds either one. | Owner's choice: a context cannot interrupt the read, so a call that returned early would leak the goroutine and its descriptor; the files are in memory and a sample takes well under a millisecond. A caller who needs a deadline runs `New` in a goroutine of its own. |
| 2026-11-27 | A guard created with `WithFreeOSMemory` calls `debug.FreeOSMemory` once the first waiting `Reserve` has waited through two published samples, at most once per stale age; the option is off by default. | Owner's choice: dropped buffers the runtime has not collected can fill the budget, and a waiting `Reserve` then waits for the runtime's forced collection. The call is a full collection that returns every free page of the process, so the caller turns it on. |
| 2026-11-27 | Under `WithFreeOSMemory` a call starts no sooner than a gap after the last one ended, and none starts while one runs. The gap starts at the stale age, doubles up to two minutes while the waiter a call ran for is still first after it, and returns to the stale age when any waiter in line is admitted. | Owner's choice: over a large live heap rich in pointers a call takes a second or more, and the runtime's metrics cannot tell beforehand whether it will help. Two minutes is the period of the runtime's forced collection. |
| 2026-11-27 | The stale age is 10 intervals. | Owner's choice: in an hour of load no sample failed at either interval on the development machine or on either target kernel, and the widest gap between two successful samples was 291 ms. |
| 2026-11-27 | The default sampling interval is 100 ms. | Owner's choice: a guard takes about 0.3% of one core at 100 ms, and a `Reserve` that waits, the call of `WithFreeOSMemory` and the detection of a stale guard all slow with the interval. |
| 2026-11-27 | `TryReserve` and `Release` at 64 goroutines may complete fewer operations per second in total than at one; 40 ns an operation at 64 is accepted. | Owner's choice: one shared atomic number bounds the total, and alternatives that lift the bound change what `Available` means. |
| 2026-11-28 | oomori keeps no default guard for the process; the application creates one, passes it on and closes it. | Owner's choice: a default needs rules for who configures and closes it and what becomes of live reservations when it is replaced. |
| 2026-11-28 | `Unlimited` returns a guard that admits every request, on every platform. | Owner's choice, on the first user's review: a program that must start when `New` fails, and its tests, would each write the same stand-in. |
| 2026-11-28 | On cgroup v1 each sample checks that the process's own level still holds its main thread, and resolves the levels again when it does not. | Owner's choice: a cgroup renamed away and replaced under the same name is otherwise read through what the guard kept. |
| 2026-11-28 | On cgroup v2 the options of the file system are left out of the second read of `mountinfo`. | Owner's choice: they belong to the one superblock of the machine, which a mount of cgroup2 anywhere changes without moving any mount. |
| 2026-11-28 | The guard calls `debug.FreeOSMemory` by default, also when a sample finds less room than the Go heap could give back; `WithoutFreeOSMemory` turns it off, and `WithFreeOSMemory` is gone. | Owner's choice: without it `TryReserve` and `CanAllocate` starve once dropped buffers fill the budget, since the guard stops admitting before the runtime would collect them. |
| 2026-11-28 | The guard counts the Go runtime's spare memory as room: its free heap, and with `GOMEMLIMIT` set the objects made since the last collection. | Owner's choice, on plan 004: counted as used, it made the guard reject 60% to 90% of a fitting burst without need; the cost is a burst that does not fit admitted about 18% more slowly and 2 kills in 100 on 5.4. |
| 2026-11-28 | The default safety margin stays 20% of the total; the README's example of `GOMEMLIMIT` is 85%. | Owner's choice, on plan 004: with the spare memory counted, 85% with a margin of 20% passed both gates of the sweep on 5.4 and 6.8. |
| 2026-11-28 | Several processes in one cgroup each take a share of the limit as `GOMEMLIMIT`, with a small margin; still no reservation coordination across processes. | Owner's choice, on plan 004: the margin alone let two processes be killed in up to 12 of 20 runs; shares of 40% with a margin of 5% were never killed in 80. |
| 2026-11-28 | The guard counts only the Go runtime's free heap as spare memory, and as room only where the Go runtime layer without it leaves no more room than the kernel; the objects made since the last collection are not spare. | Owner's choice, on plan 006: the objects since the last collection let a growing heap be killed in 46 of 80 runs, and a free heap in pieces counted everywhere let a large request be killed in every run where the cgroup bound first; the cost is 12% to 28% of a fitting burst rejected without need at `GOMEMLIMIT` 85%. |
| 2026-11-28 | The default safety margin and the README's example of `GOMEMLIMIT` are chosen again after a shorter least gap between the calls to return memory is measured; until then they stay 20% and 85%. | Owner's choice, on plan 006: under the rule now in place no pair of the sweep passes the gate on false rejections. |
| 2026-11-29 | The guard calls `debug.FreeOSMemory` when a sample leaves less room than the garbage the Go runtime is estimated to hold, the heap objects beyond the live heap of the last collection and the free heap; when it leaves less than every heap object and the free heap and no collection has completed for 30 s and a jitter of up to 3 s drawn once for each guard; and for the first waiting `Reserve` as before. | Owner's choice, on plan 007: called whenever the room was short of every heap object, a process under 300 millicores whose heap was all live made 111 to 140 futile calls in 3 minutes and used 22% to 56% of its quota; on the estimate it makes 6. A dropped cache is not in the estimate, and `TryReserve` finds it about 30 s later. |
| 2026-11-29 | A call to return memory is judged by what the Go runtime holds from the system. Calls are at least one interval apart and at least 20 times the wall time of the last call; the gap doubles after a call that lowered what the runtime holds by less than a hundredth of the total, up to 30 s, and is 30 s at once after such a call for the 30 s rule; an admission no longer changes it. | Owner's choice, on plan 007: the room also rises when another process lets go, and under that judgment the gap never grew over a heap that was all live. With the doubling up to 2 minutes a cache dropped after futile calls waited up to 114 s for its room; up to 30 s it waited 20 to 30 s, and the calls over 768 MiB all live took 8% to 12% of a 300m quota. |
| 2026-11-29 | `Stats` reports how many calls to `debug.FreeOSMemory` the guard has made and how many of them helped, as `FreeCalls` and `FreeCallsHelped`. | Owner's choice: a caller can see what the calls cost and whether they return anything. |
| 2026-11-29 | The purpose of oomori is a cheap, early hint that lets a process shed on its own and recover fast after, not a defence against the kill. Where aims conflict: the guard adds no load, then an early signal, then fast recovery after shedding, then throughput near the limit and the kill rate. | Owner's choice: a defence that never fails is not possible, the first consumer keeps running by shedding, and a guard that takes more processor time or stops the program when memory is short makes the moment worse. |
| 2026-11-29 | The design is measured against the deployment default of the first consumer: 2 to 3 guarded processes in one container of 1 core and 1 GiB, sampling every 100 ms. Ten guarded processes under 300 millicores, at 500 ms, are the stress test. | Owner's choice: the default is what is known of the deployment, and the stress test is the worst case the design is asked to survive. |
| 2026-11-29 | The guard reports a pressure level of three steps, with thresholds the caller can set, read like a query; it has no callback and no channel. | Owner's choice: a value that is read costs nothing while nobody reads it and runs none of the caller's code inside the guard. |
| 2026-11-29 | Processes in one cgroup do not coordinate their shedding; each sheds its own, in steps, by its own level. Whether the largest should shed first, by a threshold that depends on a process's share, is chosen by measurement. | Owner's choice: coordination needs a channel between the processes, and the cgroup's readings already tie the levels together. |
| 2026-11-29 | A call lets a process that has shed ask for a collection and a return of memory; it waits for a sample taken after the collection and reports the room, whether it collected and when to ask again. A call the guard's limit on collections refused is made up once when the limit allows. | Owner's choice: memory a process dropped counts as used until a collection, so without the call the process goes on shedding while the room is already there. |
| 2026-11-29 | The form of a reservation that waits is kept and frozen. | Owner's choice: the first consumer never waits. |
| 2026-11-29 | The acceptance criteria are measurements, not guarantees: the guard's cost as a share of the CPU limit, the lead time of the level, the recovery after shedding, and a kill rate no worse than before a change. The kill rate is judged on 20 runs for each change to a rule and on 59 before the first release. | Owner's choice: none of the first three follows from the design, so each can only be measured; the kill rate is a check against regressions and no longer the goal. |
| 2026-11-29 | A plan measures a `GOMEMLIMIT` that follows the room of the container, with a floor above the live heap and a breaker on the collector's processor time; oomori still does not set `GOMEMLIMIT`. | Owner's choice: with several processes the fixed limits add up to more than the container holds; whether a moving limit is safe is not known. |
| 2026-11-30 | The default safety margin stays 20% of the total and the README's example of `GOMEMLIMIT` 85%; they are chosen again once a pressure level has been measured. | Owner's choice, on plan 007: with the calls to return memory spaced by the rule of 2026-11-29, 14% to 18% of a fitting burst is rejected without need at that pair, against 24% to 28% before. A margin of 10% keeps it at or under 5% on both kernels, by 1 to 2 points, less than like cells differ by; retained growth and a free heap in pieces were measured for kills only at 20%, and a larger margin gives the earlier signal. |
| 2026-11-30 | A caller that uses the guard as a hint may ask without reserving; the cost stays as stated among the defects of the earlier implementation: callers at the same time all pass against the same number. | Owner's choice, on the review of the change of goal: the first consumer asks with `CanAllocate` alone and sheds on a refusal, and the kill runs include that configuration. |
| 2026-11-30 | `WithoutFreeOSMemory` stops only the calls the guard makes on its own; a call to reclaim still collects. | Owner's choice, on the same review: the option exists to keep the guard from adding load unasked, and a call to reclaim is asked for. |
| 2026-11-30 | The aims for the guard's cost stay 5% of the CPU limit in the stress test and 2% in the normal case, until they are measured as the acceptance criteria define them. | Owner's choice, on the same review: plan 007's 8% to 12% over 768 MiB all live is one process sampling every 100 ms, the probe's own work included, not the stress test. |
| 2026-12-01 | The level is low under one fixed threshold, 10% of the total with a hysteresis of 2%, the same for every process in a cgroup. | Owner's choice, on plan 009: with three processes in one cgroup both rules kept every process from a refusal and from a kill; under the fixed threshold all shed together, under a rule by each process's share the largest shed first. The share rule was measured for that only, and the fixed threshold is the simpler. |
| 2026-12-01 | The level is computed from the budget, not from the available amount: what a process holds in reservations does not move its level. | Owner's choice, on plan 009: the level says how full the cgroup is; a caller that reserves reads the available amount as well, and for a caller that only asks the two are the same. |
| 2026-12-01 | The aims for the guard's cost stay, and are not met where memory is short over heaps that are all live: in the costliest 10 s the guards took 15% to 16% of the CPU limit in the stress test and 4.3% to 4.7% in the normal case. A plan of its own measures a remedy, and with it the time for which a call to reclaim is refused after a call of the guard's own. | Owner's choice, on plan 009: with room the guards took 1.6% to 3.8% and 0.7% to 1.7%. A change to the rule voids the kill runs of plan 009, so it is not made there. |
| 2026-12-01 | Asking without reserving stays accepted; the documentation says that several processes in one cgroup that do so each need their own share of the limit as `GOMEMLIMIT`. | Owner's choice, on plan 009: two processes with `GOMEMLIMIT` at 90% of the limit each, asking with `CanAllocate` alone, were killed in 10 and 11 of 40 runs, and in 2 and 4 of 40 with reservations; with 40% each and a margin of 5%, in none of 20 on either kernel, either way. A pair that sheds and calls to reclaim was not measured. |
| 2026-12-01 | The default safety margin stays 20% of the total and the README's example of `GOMEMLIMIT` 85%, now that a pressure level has been measured. | Owner's choice, after plan 009: the level was measured at a margin of 20% only, where it turns low at 10% of the total and gives the lead time before the margin refuses; retained growth and a free heap in pieces are still not measured for kills at a smaller margin. |
| 2026-12-01 | The plan for the guard's cost short of room and for the gap before a reclaim comes before the plan that measures a `GOMEMLIMIT` that follows the container. | Owner's choice: that the guard adds no load is the first priority and its aim is not met; the first plan changes a rule, so the second is measured after it. |
| 2026-12-01 | A share of the limit for each process is not always possible: the first consumer runs a number of plugin processes that is not fixed. The plan that measures a `GOMEMLIMIT` that follows the container covers that case, and the first consumer's configuration under bursts. | Owner's statement, on the advice of plan 009: a share has to be set before a process starts, which needs the number of processes to be known. |
| 2026-12-02 | The net's wait is 30 s, doubles after each call the net asked for, up to 2 minutes, for as long as the room stays short of every heap object and the free heap, and returns to 30 s at a sample that is not short of it; up to half the wait is added, by a share drawn for each collection seen. This replaces the 30 s and the jitter of up to 3 s drawn once for each guard, of 2026-11-29. | Owner's choice, on plan 011: in the stress test the guards' cost fell from 4.9% to 5.5% of the CPU limit to 1.9% to 2.6%, with 2 to 3 calls by each guard in 600 s against 18 to 20. A cache dropped whole by a program that only asks is found 31 to 45 s later against 30 to 32 s, and after a long time all live within 2 minutes, 3 with `GOGC` off: 5 to 33 s in 11 runs and 114 s in one. That the guard adds no load comes before the recovery, and a program that sheds calls to reclaim. |
| 2026-12-02 | A call to reclaim is held back for 20 times as long as a call took only by a call that a reclaim waited for, and for one interval by any call of the guard. | Owner's choice, on plan 011: after calls of the guard's own the first call collected in 50 of 50 runs, in under a second, against 5 of 50 and up to 15 s. |
| 2026-12-02 | The guard's cost is the processor time with guards less the time of the same processes without one. The aims are at most 5% of the CPU limit over the run in the stress test and 2% in the normal case, and a costliest 10 s no more than the aim above the costliest 10 s without a guard. The cost is no longer judged over any 10 s. | Owner's choice, on plan 011: the Go runtime's forced collection takes 15% to 16% of the limit in one 10 s of the stress test with no guard, so no guard meets the aim over any 10 s. Under the net of this date the guards took 1.9% to 2.6% and 1.0% to 1.4% over 600 s, and the costliest 10 s was within 13 ms of the one without a guard in the stress test and 114 to 139 ms above it in the normal case. |
| 2026-12-02 | A plan of its own measures a sampler that allocates less; it comes after the plan that measures a `GOMEMLIMIT` that follows the container. | Owner's choice, on plan 011: one sample allocates about 25 KiB, so at 100 ms and short of room a guard calls about every 45 s to return its own garbage, 9 to 13 calls in 600 s in the normal case. |
| 2026-12-02 | A `GOMEMLIMIT` that follows the room of the container is not adopted; oomori does not set `GOMEMLIMIT`, and the documentation does not advise a limit that moves. | Owner's choice, on plan 010: the variant did not lower the kills of the first consumer's burst, 2 to 4 of 20 against 2 to 5 with two processes and 20 of 20 with three under either limit. Beside a process that holds a large live heap the guard's budget became the room less two margins: under 300 millicores the holder got 8% to 46% of its throughput and the other process was refused thousands of times, and under one processor the scope took 63% to 72% more processor time. |
| 2026-12-02 | The documentation says that a call to reclaim is for a process that has shed, not a way to try a refused request again, and that no setting of the guard covers requests in flight that add up to more than the container holds. | Owner's choice, on plan 010: two processes whose goroutines ask for large amounts at once and call to reclaim after a refusal were killed in 20 of 20 runs asking alone and in 8 to 10 of 20 reserving; without the call in 0 to 5 of 20, admitting nearly nothing. Three processes that shed by the level and then called were never killed. |
| 2026-12-02 | A plan of its own measures what a guard can do for large requests made at once by a number of processes that is not fixed: why a pair that reserves and calls to reclaim is still killed, the burst over a time long enough for the net, and smaller requests. Processes still do not coordinate. | Owner's choice, on plan 010: the fixed limit, the limit that follows, a margin of 40% and the call to reclaim did not keep the burst alive, and reserving lowered the kills without ending them. |
| 2026-12-03 | `memory.high` is not built in as a ceiling for the level low, until a consumer sets it. | Owner's choice, on the open questions of the design: no run set `memory.high`, nothing measured calls for it, and Kubernetes does not set it by default. |
| 2026-12-03 | The guard is not changed for what it admits when room opens after a pause; the bound on what each process has in flight is the advice. | Owner's choice, on plans 012 and 013: a pair within the bound was never killed, the kill rate is the last of the priorities, and processes do not coordinate. |
| 2026-12-03 | The rule that counts only the Go runtime's free heap as spare memory, and only where the Go runtime layer binds first, is settled. | Owner's choice: plans 007 to 013 were measured under it. |
| 2026-12-03 | What a read of `memory.stat` costs on a level with a large number of descendants is left as a limit and is not measured. | Owner's choice: the design envelope is one container in a pod. |
| 2026-12-03 | Three plans follow, in the order of the priorities: 014, the calls to return memory that help every time, in the stress test, with the bound in flight at 3 and at 10 processes; 015, a level that skips low; 016, a queue dropped from its oldest end and a drop found after the net backed off. Each states before its runs how they are read: 014 by the aims for the guard's cost, and a remedy is a plan of its own; 015 by any run that skips low, and a remedy is a plan of its own; 016 accepts a drop found within the net's wait. A runtime with `GOGC=off` and reading by a raw descriptor are not measured. | Owner's choice, on the open questions of the design: that the guard adds no load comes first, the early signal second, the recovery after shedding third. |
| 2026-12-04 | Two plans measure remedies. 017: the gap between the guard's own calls to return memory doubles after each call while the room stays short, whether or not the call helped, up to a ceiling of 30 s or of 60 s, both measured, and a waiting `Reserve` is under it; how long a waiter then waits is measured beside the cost. 018: for a level that skips low by the speed of the growth, the documentation and a band of low that fits the growth, with no change to the code; for the free heap, a variant in which the level is read without it is measured, and adopting it is decided on the report. Neither plan adopts its variant. | Owner's choice, on plans 014 and 015: the guards cost 12.8% to 17.3% of the CPU limit against an aim of 2% with every call helping, and by the arithmetic a call every 30 s in each process puts the guards at 1.5% to 1.8% in the normal case and 4.8% to 6.6% in the stress test; a rule that reads the CPU limit cannot bound a container whose number of processes the guard does not know. Sampling faster near the band adds load where memory is short, and the rule of the budget is settled. |
| 2026-12-04 | The gap between the guard's own calls to return memory doubles after each such call while the room stays short, whether or not the call helped, up to a ceiling of 30 s by default; one option lets a caller with processor time to spare lower the ceiling. The guard's gaps for its own calls become one. The net's call and a call that `Reclaim` asks for are not under it. The documentation says that a process held at the margin sheds and calls `Reclaim`. A plan of its own builds it, and open question 19 of the design closes with it. | Owner's choice, on plan 017 ([report](research/2026-12-04-gap-that-doubles.md)): under a ceiling of 30 s, net of the probe's callers asking again after a refusal, the guards cost 1.4% to 2.0% of the CPU limit with 3 processes and 3.3% to 3.6% with 10, as the mean of a kernel, where today's rule costs 11.8% to 15.6% and 14.3% to 20.4%; a ceiling of 60 s costs no less and admits half as much; the two kernels agree. What it takes away is accepted, the guard's load coming before the throughput: at the margin a process is admitted 7% to 28% of what it is today, and a waiter, a burst that begins within the gap and a cache dropped with no call to `Reclaim` wait up to 30 s. |
| 2026-12-04 | The aims for the guard's cost, 2% and 5% of the CPU limit and the costliest 10 s, are unchanged where memory is not short. At the margin, where processes are refused and the guards' calls return memory, the guard is judged by how often each process calls, which the ceiling of the gap bounds; the processor time is reported, and the costliest 10 s is not judged there. | Owner's choice, after plan 017: a collection where memory is nearly used up is work that a process short of memory has to do, and the ceiling bounds it for each process. The calls of an episode come close together while the gap is still short, so the costliest 10 s was over the aim in 8 of 10 pairs under 30 s where the run was at the aim or within it. |
| 2026-12-04 | The cost is confirmed after a change by a small fixed set of runs of about an hour and a half, read against a control that waits as a refused caller does, and no plan is opened to settle a difference of about half a percent of the CPU limit. | Owner's choice: the runs of plans 011, 014 and 017 had reached their precision, and in plan 017 the probe's own loop cost more than the guards net of it. |
| 2026-12-05 | The level stays read from the budget: the variant that reads it without the free heap is not adopted. The documentation says that a level can go from normal to critical with no low between, by the speed of the growth or beside a free heap nearly as large as the budget; it advises to do at critical what is done at low, and names a band of low of twice the growth in an interval. Open question 15 of the design closes. | Owner's choice, on plan 018 ([report](research/2026-12-05-remedies-for-a-level-that-skips-low.md)): no process of 780 skipped low with a band of twice the growth in an interval; with the guard's calls a skip beside a free heap lasts one call, 11 to 12 ms. The variant removed that skip in 60 runs, but its level did not follow the budget: its holder read low for 37 to 38 s, and for the whole run under `WithoutFreeOSMemory`, while 583 MiB were available to it, and a level that was low stayed low after the memory was dropped, against the recovery after shedding. |
| 2026-12-05 | macOS reads host memory through `sysctl` with the standard library, and gopsutil is no longer required. The tests run on macOS at every change. This replaces the decision of 2026-11-25 on gopsutil and, for macOS, the one on verification without execution. | Owner's choice, after a probe of a macOS runner ([plan 020](plans/020-macos-host-memory-without-a-dependency.md)): every value needed has a name there, and a module that requires oomori listed gopsutil and eight of its modules on every platform. The available amount is defined differently, about a tenth of the total above the free and inactive pages. |
| 2026-12-05 | The module's minimum Go version is 1.25, the `go` directive of `go.mod`, and a job of the workflow builds and tests with that version. | Owner's choice before the first release: the newest call of the standard library in use is `sync.WaitGroup.Go` of Go 1.25, and with Go 1.25.10 the module passed `go vet`, its tests with the race detector, and `go vet` for Windows, macOS and FreeBSD. |
| 2026-12-05 | The README introduces oomori and shows its use by example, and has no section on its status. The detail a program needs is in a user guide, `docs/guide.md`, apart from the specification and the design. | Owner's choice: a release is being prepared, and the README is to be easy to read, with the detail in a document of its own. |
| 2026-12-05 | The mounts of the cgroup hierarchy are checked once, when the levels are resolved, and not on every sample: the direction of 2026-11-26 is now the decision. | Owner's choice before the first release: in an hour on each target kernel no mount a guard depends on changed, and the two side effects that were found are closed. |
| 2026-12-05 | In the statistics the readings of the cgroup levels are `Cgroups`, of type `CgroupStats`, where they were `Levels` and `LevelStats`; and the values of `Tightest` that are not a cgroup's path are the exported constants `TightestHost`, `TightestBound` and `TightestGoRuntime`. | Owner's choice before the first release: `Level` already names the pressure level in the same struct, and a caller compared the three values as strings typed by hand. |
| 2026-12-05 | `Guard` is a struct, and `New` and `Unlimited` return a pointer to it; it was an interface. A program that puts another guard in its place, in a test, declares an interface of the methods it calls. | Owner's choice before the first release: a method added to an exported interface breaks every type outside the package that implements it, one type implements it, and a type outside the package cannot make a live `Reservation` in any case. |
| 2026-12-05 | A cgroup v2 level that has no memory controller when the levels are resolved is asked for its controllers again at every sample, and the levels are resolved again once it has one. | Owner's choice, on an outside review before the first release: the controller can be enabled and a limit set while the process runs, with no change to its path or to a mount, and the guard then went on without that limit, against requirement 4. |
| 2026-12-06 | A published sample offers the waiters of `Reserve` the room that was there and the room it gives back in one step. This is a correction to the form that waits, which stays frozen otherwise. | Owner's choice, on a second outside review: a waiter that needed both parts could lose the new room to a `TryReserve` that ran between the two steps, against the decision of 2026-11-27. |
| 2026-12-06 | A level taken for the real root of cgroup v2 is looked at again at every sample, and the levels are resolved again once it has a `memory.max`. | Owner's choice, on the same review: the root of a cgroup namespace reads like the real root while its controller is switched off and on, and stayed out of the readings after it. |
| 2026-12-06 | The documentation says that the level usually turns low before a refusal, and that what a process can admit within an interval is the sum of the requests it starts in that time, which is more than it has in flight at once where requests are dropped faster than an interval. | Owner's choice, on the same review: a level follows the budget and can skip low, and what is dropped counts as used until a collection. |
| 2026-12-06 | The kill runs before the first release are accepted: the gate of acceptance criterion 4 is met on both kernels, and the first release is not held for the one cell that is not settled, two processes that reserve with `GOMEMLIMIT` at 90% of the limit each, on 5.4. | Owner's choice, on plan 022 ([report](research/2026-12-06-kill-runs-before-the-first-release.md)): no enforced run of the 15 gated cells was killed in 59 on either kernel. That cell was killed in 14 of 80 runs where it had been 4 of 40, which the runs do not tell apart; the kill rate is the last of the priorities, that configuration was killed before, and the shares the documentation advises were never killed in 200 runs. |
| 2026-12-06 | The Windows reader is verified by execution: a job of the workflow runs the tests on Windows at every change, and a test compares the reader with what the system's management interface reports. This replaces "verified without execution" of 2026-11-25 for Windows. | Owner's choice after the first release: the reader had never been run, and a hosted Windows runner runs it at no cost to the repository. |
| 2026-12-06 | An invalid option and a value of `OOMORI_MEMORY_LIMIT` that is not a size are returned as `ErrInvalidConfig`, so that a program can tell a setting that is wrong from a machine that cannot be read. A failed read never matches it, and on a platform without a reader `TotalMemory` and `AvailableMemory` still return `errors.ErrUnsupported` without checking the variable. | Owner's choice, on [plan 024](plans/024-what-a-user-needs-before-v1.md): the fallback the documentation shows, `Unlimited` when `New` fails, turned the guard off for a mistyped value, which the documentation says is never ignored. |
| 2026-12-06 | From v1.0.0 the documented meaning of the API is kept until a new major version: the exported names and their signatures, what the reference says they mean, the named errors, the name of the environment variable and the values it accepts, the levels, the states and the values of `Tightest`. A minor release can add to the API, and can change a default or what the guard does on its own between calls, which the changelog then names. The [user guide](guide.md#compatibility) has the list. | Owner's choice, on [plan 024](plans/024-what-a-user-needs-before-v1.md): a program that takes a v1 needs to know what a release keeps, and a promise of the defaults and of the guard's own rules as well would freeze numbers that a measurement can still move. |
| 2026-12-07 | v1.0.0 is released, and the API is stable from it. | Owner's word: the first consumer has run a release under its own load. What a release keeps was decided on 2026-12-06, and private reporting of vulnerabilities is enabled on the repository. The runs that the one change since v0.1.0 owed were made: its checks on both target kernels, and the cost runs on 6.8 ([report](research/2026-12-07-runs-owed-before-v1.md)). |
