# oomori specification

This document states what oomori must do.
It changes only when the repository owner decides something;
every such decision is listed in the [decision log](#decision-log).
How the requirements are met is in [design.md](design.md).

## Purpose

oomori is a Go library that provides a runtime memory guard.
A process asks it, at run time and at very low cost, whether an allocation of a given size is safe to make.
The process may also reserve that size before allocating.

The guard greatly reduces the chance of an out-of-memory kill.
It does not guarantee that one never happens:
allocations the guard is not asked about, other processes and kernel memory can all exceed its estimate.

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
and that code is verified by compilation and by tests on fixtures, never by running it on those systems.
On any other platform the package compiles and the functions return `errors.ErrUnsupported`;
the guard admits every request and says so in its statistics.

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

## Non-goals

- A guarantee that the process is never killed for lack of memory.
- Triggering garbage collection on the query path.
- Setting `GOMEMLIMIT`.
  That is left to `automemlimit/memlimit`;
  oomori supplies the total memory function it needs and only reads the current limit.
- Coordinating reservations across processes.
  Each process has its own guard, and guards in the same cgroup do not see each other's reservations.
- Using `go:linkname` to read Go runtime internals.
- On Windows and macOS: detecting container or job limits, running out-of-memory experiments, and verifying the code by execution.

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
| 2026-11-30 | The default safety margin stays 20% of the total and the README's example of `GOMEMLIMIT` 85%; they are chosen again once a pressure level has been measured. | Owner's choice, on plan 007: with the calls to return memory spaced by the rule of 2026-11-29, 14% to 18% of a fitting burst is rejected without need at that pair, against 24% to 28% before. A margin of 10% keeps it at or under 5% on both kernels, by 1 to 2 points, less than like cells differ by; retained growth and a free heap in pieces were measured for kills only at 20%, and a larger margin gives the earlier signal. |
