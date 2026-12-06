# oomori design

This document describes how oomori meets [spec.md](spec.md), as currently designed.
It is kept current: when an experiment or the implementation settles something, the text here changes.
How a program uses oomori is in the [user guide](guide.md); this document gives the reasons and the measurements.

Each claim about the kernel or about another library carries one of three labels:

- **measured** — run on a real kernel; the report is cited from [research/](research/).
- **read** — taken from source code or documentation, not executed.
- **unverified** — an expectation that nothing has checked yet.

## Architecture

```
background sampler (every 100 ms by default)
  ├─ cgroup levels: limit, usage, inactive file pages
  ├─ host: MemTotal and MemAvailable from /proc/meminfo
  └─ Go runtime: runtime/metrics
        ↓ computes the budget and applies the change to one atomic number
query path (one or two atomic loads; no file read, no system call, no allocation, no lock)
  Available()   : reads the number
  CanAllocate(n): number ≥ n
  TryReserve(n) : the same test and the subtraction, in one compare-and-swap
```

The sampler is the only code that reads `/proc` and the cgroup files, and one goroutine runs it.
A large reservation asks that goroutine for a fresh sample and waits; see [Large allocations](#large-allocations).

The code is in four packages.
The root package holds the guard, its options and the formulas, and no file of its source has a build tag.
`internal/cgroup` resolves the cgroup levels and reads them,
and gives the guard one reader of the levels of the running process, which is nil on a platform without cgroups.
`internal/hostmem` reads the memory of the machine, with one file for each system that calls it
and the decoding of each answer in files without a build tag.
`internal/bytesize` parses the caller's bound.
The formulas take the memory of the machine from one function that returns the total and the available amount,
so a platform without cgroups supplies that function and nothing else.
`internal/cgroup/cgrouptest` builds the directory trees with stated mount IDs,
which the tests of the root and of `internal/cgroup` run on;
it is an ordinary package that imports `testing`, because a `_test.go` file cannot be shared between packages.

## Three quantities

The design uses three different amounts of memory, and they must not share a name.

| Name | Definition | Where it lives |
|---|---|---|
| raw available | the least headroom over every visible cgroup level, the host and the caller's bound | computed by the sampler; returned by `AvailableMemory` |
| budget | the lesser of raw available and the Go runtime headroom, minus the safety margin | kept by the sampler |
| available | budget minus held | one atomic number; returned by `Guard.Available` |

`held` is everything reserved and not yet handed back to the sampler; [Reservations](#reservations) defines it.

## Arithmetic

All amounts are bytes.
Readings are `uint64`; the budget and the available amount are `int64`, because they can be negative.

- **No limit** is recognised before any arithmetic.
  cgroup v2 writes `max`.
  cgroup v1 writes the top of the `int64` range rounded down to the page size,
  which is `9223372036854771712` with 4 KiB pages (measured) and a different number with other page sizes (read);
  oomori treats any cgroup v1 value of 2^62 or more as no limit, so the test does not depend on the page size.
- A level with no limit contributes nothing to a minimum.
- On cgroup v1 the limit of a level is the lesser of `memory.limit_in_bytes` and `hierarchical_memory_limit`,
  at every visible level, each tested for "no limit" first.
  The level has no limit only when both have none.
- Every subtraction of readings clamps at zero.
  Two files are never read at the same instant, so inactive file pages can exceed usage,
  and usage can exceed a limit that was just lowered.
- `/proc/meminfo` reports kB, which is 1024 bytes; a product that does not fit `uint64` is an error.
  A missing `MemTotal` or `MemAvailable`, or another unit, is an error.
- A key that a formula needs and `memory.stat` lacks is an error, never 0 and never "no limit":
  `inactive_file` on cgroup v2, `total_inactive_file` and `hierarchical_memory_limit` on cgroup v1.
- The checks on units and on the size of a reading apply to the keys the formulas use, and to nothing else in those files.
  `/proc/meminfo` has lines without a unit and lines larger than any memory,
  and a cgroup v1 `memory.stat` on a node with swap accounting has `hierarchical_memsw_limit` at the "no limit" value (read);
  a parser that judged every line would fail on a healthy system.
- A reading above 2^60 bytes that is not a "no limit" value is an error, and so is a bound above 2^60.
  No machine has that much.
  Rejecting is the conservative choice: clamping two large operands to the same ceiling would cancel a real difference between them.
  Within that domain no sum or difference in this document can leave the `int64` range:
  the total, the margin and what is held are each at most 2^60, so the budget and the available amount stay within ±2^61.
- The safety margin is computed in whole numbers.
  The fraction is validated once, as `fraction >= 0 && fraction < 1`, a test that a NaN fails,
  and rounded to the nearest part per million, `parts`.
  The margin is `(total / 1000000) × parts + ((total mod 1000000) × parts) / 1000000`,
  which is `total × parts / 1000000` rounded down, without an intermediate value that could overflow.
  No floating-point value is converted to an integer while sampling,
  because that conversion gives different results on different architectures when it overflows.

## Headroom

For every cgroup level `i` the process can see, from its own level upwards:

```
workingSet_i = usage_i − inactiveFile_i          (0 when inactiveFile_i ≥ usage_i)
headroom_i   = limit_i − workingSet_i            (0 when workingSet_i ≥ limit_i; no term when the level has no limit)
```

The usage that goes with a limit is the usage of the same level.

```
headroom_host  = min(MemAvailable, MemTotal)
headroom_bound = bound − workingSet_own          (only when the caller supplied a bound; 0 when workingSet_own ≥ bound)
rawAvailable   = min(headroom_i of every limited level, headroom_host, headroom_bound)
total          = min(MemTotal, limit_i of every limited level, bound)
```

`workingSet_own` is the working set of the lowest cgroup level that gave a usage reading:
the process's own level, or the nearest level above it when its own has no memory files.
Where no level gave one, on Linux or on another platform, it is `MemTotal − MemAvailable`,
the used memory of the whole machine.
Because of the clamp on `headroom_host`, the raw available amount never exceeds the total.

Two things are in no term, by the owner's decision.
`memory.high` is not a limit: no level's `limit_i` is lowered by it, and the file is not read.
Swap is not available memory: no term adds free swap, and no formula uses a swap limit or a swap usage,
though a `memory.stat` that is read can hold such keys.

The Go runtime layer:

```
spare       = heapFree
used_go     = total − released − spare           (runtime/metrics; 0 when that is below 0)
headroom_go = GOMEMLIMIT − used_go               (0 when used_go ≥ GOMEMLIMIT; no term when GOMEMLIMIT is unset)
```

`heapFree` is `/memory/classes/heap/free`, the free heap the runtime holds and has not returned.
The spare memory is what the runtime reuses before it asks the system for more: its free heap.
Plan 004 also counted, under `GOMEMLIMIT`, the objects made since the last collection, `/memory/classes/heap/objects` minus `/gc/heap/live`;
but `/gc/heap/live` is what the last collection marked, so the difference holds what was made and kept since,
and with `GOGC=off` and nothing collected yet, a guarded heap that kept growing was killed in 9 to 14 of 20 runs
([measured](research/2026-11-28-spare-memory-under-retained-growth.md) on 5.4 and 6.8).
The kernel counts the spare memory as used in every term,
so the budget below adds it back to the raw available amount, capped at the total,
but only where the Go runtime layer without it leaves no more room than the kernel: `headroom_go − spare ≤ rawAvailable`.
A free heap in pieces does not hold one large allocation, and the runtime maps more for it.
Where the Go runtime layer binds first, the runtime returns the pieces before it grows past `GOMEMLIMIT`,
so it cannot map past the kernel's room;
elsewhere, with `GOMEMLIMIT` unset or beside a sibling where the cgroup binds first,
a request that only the free heap made fit was killed in every run under the free heap counted everywhere
([measured](research/2026-11-28-spare-memory-under-retained-growth.md) on 5.4 and 6.8).
The budget rises by the whole free heap when `headroom_go − spare` falls to `rawAvailable`.

`/gc/gomemlimit:bytes` is read on every sample, so a limit changed at run time takes effect on the next one.
It reads `math.MaxInt64` when no limit is set (read), and that value means the layer has no term.
With nothing counted as spare a fitting burst was rejected without need 60% to 90% of the time,
and a steady load paced well under its limit got a quarter of its throughput;
counting the objects since the last collection as well, at most 21% and all of it
([measured](research/2026-11-28-sweep-steady-and-spare-memory.md));
with the free heap counted only where the Go runtime layer binds first, 25% to 30% at `GOMEMLIMIT` 85% and the default margin,
and a quarter again ([measured](research/2026-11-28-spare-memory-under-retained-growth.md));
with the calls to return memory spaced as the [Go runtime layer](#go-runtime-layer) has them, 14% to 18% and all of it
([measured](research/2026-11-29-calls-to-return-memory.md)).

```
safetyMargin = total × parts / 1000000           (rounded down; parts is the fraction in parts per million, 200000 by default)
credit       = spare when GOMEMLIMIT is set and headroom_go − spare ≤ rawAvailable, else 0
budget       = min(min(rawAvailable + credit, total), headroom_go) − safetyMargin
```

The margin's base is `total` in every topology: with no cgroup limit it is the memory of the machine,
and with a caller's bound below every limit it is the bound.
`GOMEMLIMIT` is not in `total`, so where each of several processes sets its own share as `GOMEMLIMIT`,
the margin of the whole limit comes out of each share, and has to be small.

"Tightest", in this document and in the statistics, means the term with the least headroom, not the lowest limit.

## What is visible depends on the deployment

| Deployment | Visible levels | Ancestor limits | Ancestor usage | Evidence |
|---|---|---|---|---|
| process or systemd service on the host | every level | read per level | read per level | cgroup v2: [measured](research/2026-11-25-cgroup-v2-host-observations.md) on 6.17, host only; cgroup v1: every level was read from the node on 5.4 in the [pod](research/2026-11-25-k8s-1.23-pod-visibility.md) and [Docker](research/2026-11-25-docker-podman-visibility.md) measurements |
| cgroup v1 container or pod, privileged or not | its own level only | `hierarchical_memory_limit` gives the least limit of the whole hierarchy | not visible | [measured](research/2026-11-25-k8s-1.23-pod-visibility.md) on 5.4 in a Kubernetes v1.23 pod with containerd and the systemd cgroup driver; [earlier](research/2026-11-24-cgroup-v1-container-visibility.md) on 5.4 and 6.1 with mounts set up by hand |
| cgroup v2 container or pod in its own cgroup namespace | its own level only | not visible | not visible | [measured](research/2026-11-25-k8s-1.31-pod-visibility.md) on 6.8 in a Kubernetes v1.31 pod, and [under Docker and Podman](research/2026-11-25-docker-podman-visibility.md) |
| cgroup v2 container in the cgroup namespace of the host, with the whole hierarchy mounted | every level | read per level | read per level | the same two measurements: a privileged pod under containerd, and `--cgroupns=host` under Docker and Podman |

Visibility follows what the cgroup mount shows, not the cgroup namespace alone.
A process in the cgroup namespace of the host whose mount shows only its own directory sees one level:
that is every cgroup v1 container measured, and any process whose mount point is covered by a bind mount of its own level.

Which namespace a container gets is the engine's choice and cannot be inferred:
under containerd a privileged cgroup v2 pod shares the namespace of the node,
while a privileged Docker or Podman container keeps its own.
For a container in its own namespace the cgroup driver changes the path on the node and nothing the container can see.

Measured with a kubelet on containerd, with Docker under both cgroup drivers,
and on cgroup v2 with Podman as root under both managers and rootless
([report](research/2026-11-25-docker-podman-visibility.md)).
Rootless Docker and a kubelet on Docker are unverified and will stay so: the owner moved them out of scope.
Podman on cgroup v1 is unverified and will stay so: the owner decided not to measure it.

## Resolving the cgroup directory

Which mount a process sees at a path cannot be told from the order of `/proc/self/mountinfo`:
a mount can be moved over another, and the entries do not follow.
So oomori does not infer visibility.
It opens the directory and asks the kernel which mount the directory is on.

1. **Which version.**
   `/proc/self/cgroup` alone decides.
   Controllers are matched as whole names in a comma-separated list, there and in the mount options alike.
   A line for the `memory` controller means cgroup v1, and the mounts that count are cgroup v1 mounts carrying `memory`.
   This is so on the hybrid layout too, where a cgroup v2 mount exists beside them with no controllers
   ([measured](research/2026-11-25-automemlimit-real-kernels.md) on Ubuntu 20.04); oomori never falls back from one to the other.
   Otherwise a `0::` line means cgroup v2.
   Neither line means no cgroup level is visible.
2. **The path.**
   The path from that line must start with `/` and have no empty, `.` or `..` component, so `/a//b` is refused;
   otherwise the resolution fails.
   The kernel writes `..` there when a process was moved outside the root of its cgroup namespace (read).
3. **Candidates.**
   The mounts of the needed kind in `/proc/self/mountinfo`, with its octal escapes decoded,
   whose root field is `/` or a prefix of the process's path by whole path components,
   so that `/foo` is a prefix of `/foo/bar` and not of `/foobar`.
   An entry whose root field or mount point has an empty, `.` or `..` component is not a candidate, and is skipped without an error:
   a container that also mounts the hierarchy of its host gets such a root field for that mount (read).
   A line of `mountinfo` that does not parse fails the resolution, whatever mount it describes:
   a skipped line could be a candidate, and a level would then look invisible and its limit would be missed.
4. **Which levels are visible.**
   The levels of the process are its own cgroup and every cgroup above it, up to the root: each prefix of its path.
   A candidate shows a level when the candidate's root field is a prefix of the level's path
   and the walk below reaches the level's directory.
   A candidate supplies a level when it shows it and every file the level needs passes the check on files below.

   The walk never trusts a path string.
   It opens the candidate's mount point, then each further component relative to the directory before it,
   never following a symbolic link, and after every open asks the kernel which mount the open directory is on:
   the mount ID in `/proc/self/fdinfo/` must equal the candidate's mount ID in `mountinfo`
   ([measured](research/2026-11-26-mount-id-and-kept-descriptors.md) on 5.4 and 6.8,
   on the node and in a container that is not privileged).
   A mount covering the candidate, a mount moved over it, a mount placed anywhere on the way down, on the directory itself included,
   and a symbolic link that leads back onto the candidate from elsewhere, all fail this,
   and the candidate then does not show the level
   ([measured](research/2026-11-26-resolver-under-real-mounts.md) on 5.4 and 6.8, with the mounts placed by root on the node).
   An open that fails because nothing is there, because what is there is not a directory, or because it is a symbolic link
   (`ENOENT`, `ENOTDIR`, `ELOOP`) means the candidate does not show the level.
   A cgroup removed before the open fails the same way:
   an open relative to the kept directory of a removed cgroup gives `ENOENT`
   ([measured](research/2026-11-28-cgroup-replaced-under-path.md) on 5.4 and 6.8).
   Any other error of an open fails the resolution, even when another candidate could supply the level:
   a mount point that refuses access is not known to be hidden.
   Then `mountinfo` is read again.
   Every candidate is compared, one that showed no level included.
   When the entry of a candidate is missing or changed there, the mounts moved during the walk and the resolution fails;
   that is never taken to mean that a level is not visible.
   On cgroup v2 the options of the file system are left out of the comparison, by the owner's decision:
   they belong to the one superblock of the machine, and a mount of cgroup2 from the initial user namespace,
   anywhere on the machine, sets them without moving any mount
   ([measured](research/2026-11-28-cgroup2-options-during-the-walk.md) on 6.8).
   On cgroup v1 they stay in it, since they name the controllers a candidate is chosen by.
   The open directory pins its mount, so a mount ID that was freed and given to another mount in between cannot pass.
   A mount ID that cannot be read fails the resolution.
   With the resolver held between its steps, a candidate moved or unmounted after the walk failed the resolution,
   no new mount got a mount ID held by an open directory, and a mount ID that could not be read failed the resolution
   ([measured](research/2026-11-28-resolver-held-between-steps.md) on 5.4 and 6.8, with the mounts placed by root on the node).
   A mount placed over the candidate after the walk leaves its entry unchanged and is not seen by that resolution,
   which reads the real files through the directories it kept; it is a mount placed after the levels were resolved.

   The descriptor of a verified directory is kept until the levels are resolved again.
   A level's files are opened relative to it, never by path, without following a symbolic link,
   and each opened file must be on the same mount as its directory, since a bind mount can cover a single file.
   A candidate with a file that is not is rejected as the source of that level, and the next candidate is tried.
   The files in question are every one the level is read through:
   `cgroup.controllers`, the limit, the usage and `memory.stat`, and `memory.use_hierarchy` on cgroup v1
   ([measured](research/2026-11-26-resolver-under-real-mounts.md) for each of them on 5.4 and 6.8),
   and on cgroup v1 `tasks` of the process's own level below the root, which the check of membership reads.

   A level is visible when some candidate shows it, and it is read through the first candidate that supplies it,
   whatever the order of the candidates.
   When a level is visible and no candidate supplies it, the read fails:
   the level is not dropped, and the result does not fall back to the host terms.
   A level whose candidate is hidden for the leaf can still be read for the parent, when the parent's directory passes,
   and two candidates that each show part of the path supply their parts
   ([measured](research/2026-11-26-resolver-under-real-mounts.md) on 5.4 and 6.8).
   When the mount ID of an open directory or file cannot be read or parsed, the resolution fails;
   it is never taken to mean that the level is not visible.

   | Measured case | Path in `/proc/self/cgroup` | Root field of the mount | Directory of the own level |
   |---|---|---|---|
   | own cgroup namespace, cgroup v1 or v2 | `/` | `/` | the mount point |
   | namespace of the host, cgroup v2 | the path as the node sees it | `/` | that path under the mount point |
   | namespace of the host, cgroup v1 container | the path as the node sees it | that same path | the mount point |

   Joining the root field's remainder to the mount point gave an existing directory in all 41 container cases and in every pod
   ([report](research/2026-11-25-docker-podman-visibility.md)); the mount ID test was not part of those runs.
5. **Levels that are not visible.**
   The result uses the levels that are visible.
   The statistics say whether any level is visible, and list by its path each level that gave a reading,
   the process's own first when it is among them;
   a visible level without memory files is not listed.
   When none is visible, only the host terms apply.
   At `New` neither case is an error; each is a blind spot when a limit exists on a level the process cannot reach.
   A running guard is stricter, as [Sampling and states](#sampling-and-states) says.
6. **A missing file.**
   On cgroup v2 every visible level must have a readable `cgroup.controllers`; if not, the read fails.
   A level whose `cgroup.controllers` does not list `memory` has no memory files and is skipped ([measured](research/2026-11-26-resolver-under-real-mounts.md) on 6.8).
   The controller can be enabled for it later, without a change to its path or to any mount, and a limit set (read),
   so every read asks such a level for its controllers again and the levels are resolved again once it lists `memory`.
   A level taken for the real root is looked at again as well: every read tries its `memory.max`.
   The root of a cgroup namespace reads like the real root while its controller is switched off and on again,
   and would otherwise stay out of the readings.
   The first was followed on 6.8 about 0.2 s after the change, at an interval of 100 ms,
   from the host's mount and from the root of a cgroup namespace
   ([measured](research/2026-12-06-memory-controller-enabled-run-again.md)).
   The second is tested on a fixture tree and unverified on a real kernel:
   a level other than the real root lists `memory` and has no `memory.max` only between two steps of a resolution.
   Otherwise the level's `memory.max`, `memory.current` and `memory.stat` must be readable, with one exception:
   at the mount point of a mount whose root field is `/`, when `memory.max` and `memory.current` both do not exist,
   the level is the real root of the hierarchy and is skipped (measured on 6.8 and 6.17).
   The root of a cgroup namespace sits at such a mount point too, and there the files exist and are read
   ([measured](research/2026-11-25-k8s-1.31-pod-visibility.md)); existence of the files, not the mount, decides.
   On cgroup v1 every visible level's files must be readable.
   Any other missing or unreadable file fails the read.
   A failed read is never taken as "no limit".
   When every visible level was skipped, only the host terms apply.
7. **`memory.use_hierarchy`.**
   On cgroup v1 an ancestor's limit applies only when it is 1 (measured on 5.4), which is what systemd sets.
   oomori reads it at every visible level and refuses to run when any reads 0:
   `New` and the two functions return an error, and a running guard's sample fails.
   No arithmetic is defined for that configuration.

A failed resolution is an error, never "no limit".

## Known blind spots

These follow from the visibility table; the [user guide](guide.md#what-the-guard-cannot-see) names those a program meets.

- When the limit comes from an ancestor, the usage of everything else under that ancestor is not visible.
  On Kubernetes that ancestor is `kubepods.slice`, or the pod.
  The process's own usage is only a lower bound of the ancestor's usage, so the headroom is optimistic.
  Only the safety margin covers this.
  A burst in a container beside a sibling holding 96 MiB, under a slice of 256 MiB, was killed in every one of 40 guarded runs
  ([measured](research/2026-11-28-oom-kill-rates.md) on 5.4 and 6.8).
- The usage of other pods on the node shows up only in the host-wide `MemAvailable`.
- On cgroup v2 an ancestor's limit is not visible to a process whose mount shows only its own level
  ([measured](research/2026-11-25-k8s-1.31-pod-visibility.md) on 6.8).
  `memory.stat` has no counterpart of `hierarchical_memory_limit`,
  and no other file in the cgroup directory reports an ancestor's limit.
  A burst in a container under a slice of 256 MiB was killed in every one of 40 guarded runs on 6.8,
  and in none on 5.4, where the container's `hierarchical_memory_limit` carries the slice's limit;
  with `OOMORI_MEMORY_LIMIT=256Mi` none was killed on either
  ([measured](research/2026-11-28-oom-kill-rates.md)).
- In Kubernetes the invisible ancestors are the pod, the quality-of-service slice and `kubepods.slice`.
  The pod has a limit only when every container has one, and it is their sum, so it is never the lower limit.
  Its room can still run out first, by what is charged to the pod outside its containers;
  only the safety margin covers that.
  `kubepods.slice` carries the limit of the node:
  with the defaults of kubeadm it equals `MemTotal`, so a container without a limit still gets the right total.
- A node that reserves memory for the system sets the limit of `kubepods.slice` below `MemTotal`
  ([measured](research/2026-11-25-k8s-reserved-memory.md) with 512 MiB reserved).
  On cgroup v1 a container without a limit still finds it in `hierarchical_memory_limit`.
  On cgroup v2 it finds nothing, and the total oomori computes is too high by the reserved amount.
  For this case the caller can supply the limit; see [A limit supplied by the caller](#a-limit-supplied-by-the-caller).
- cgroup v1 with `memory.use_hierarchy` set to 0 is refused, not handled;
  see [Resolving the cgroup directory](#resolving-the-cgroup-directory).
- A bound supplied through the environment is read once and never changes.
  A process's environment is fixed when it starts (read),
  so a later change on the node reaches the process only when it is restarted.
- Memory that was allocated and not yet written is in no account once its reservation is released.
  The kernel charges a page when it is first written, and the Go runtime can hand out fresh pages unwritten (read).
  With `GOMEMLIMIT` set the Go runtime layer counts such memory, which helps only when that layer is the tighter term;
  when a cgroup level or the host is tighter, and always without `GOMEMLIMIT`, nothing counts it.
  This is why a reservation is released after the memory was written, not after it was allocated.
  A second reservation of 120 MiB, after a first was released unwritten,
  was admitted in every run where the cgroup was tighter,
  and in none where `GOMEMLIMIT` was ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md) on 5.4 and 6.8).
- A bound on a process outside any cgroup is compared with the used memory of the whole machine,
  so other programs' usage counts against it.
- A level hidden by another mount cannot be read unless a second mount shows it.
  That holds for the leaf and for a level in the middle, on cgroup v1 and v2 alike:
  on cgroup v1 `hierarchical_memory_limit` of a readable ancestor covers that ancestor and those above it, never a level below.
  A guard created in that state runs on the levels it can read, or on the host terms alone when it can read none.
- A process moved to a cgroup whose own level no mount shows:
  a running guard fails its samples then and ends up stale.
- Several processes in one cgroup, each with its own guard.
  Reservations do not cross processes, so only the cgroup's readings tie the guards together:
  what one process admits reaches the others once it is written and sampled, and until then they can admit against the same room.
  The safety margin covers that, and a shorter interval narrows it.
  The margin must then cover the sum, over the other processes,
  of what each can admit before a guard's next published sample shows it:
  what it holds in reservations, what it released before writing,
  and what it writes within one interval of the reading guard,
  or within its stale age when that guard's sampler falls behind.
  The rule that a release returns only on a sample begun after it keeps a process's own account,
  and adds nothing for the others,
  who never see its reservations.
  `TryReserve` bounds what one process admits within one of its own intervals by its budget;
  `CanAllocate` holds nothing, so a path that only asks admits any amount within an interval, and its peak counts in full.
  Each process runs its own sampler, so the cost of sampling grows with the number of processes.
  Two guarded processes bursting in one scope of 256 MiB were killed in 12 of 20 runs on 5.4, twice,
  and in 0 and 1 of 20 on 6.8, once the guard returned free memory by default;
  with the spare memory counted as well, in 6 and 7 of 20 on 5.4 and in 0 and 2 of 20 on 6.8:
  a call lowers the usage both guards read, and both admit into it
  ([measured](research/2026-11-28-oom-kill-rates.md), [again](research/2026-11-28-sweep-steady-and-spare-memory.md)).
  With the free heap alone counted, in 50 runs, 24 and 18 on 5.4 under cgroup v1 and v2, and 3 and 1 on 6.8 under v2 and v1:
  the kernel decides it, not the version of cgroup
  ([measured](research/2026-11-28-spare-memory-under-retained-growth.md)).
  Under the present rule, in 20 runs, 1 on 5.4 and none on 6.8;
  with `GOMEMLIMIT` at 90% of the limit in each process, 4 of 40 on 5.4 and 2 of 40 on 6.8,
  and 11 and 10 of 40 when both only ask with `CanAllocate`.
  Before the first release, under the rules as they stand, 14 of 80 on 5.4 and 1 of 20 on 6.8,
  and 21 of 80 and 5 of 20 when both only ask
  ([measured](research/2026-12-06-kill-runs-before-the-first-release.md));
  the 14 of 80 are not told apart from the 4 of 40, and a rise on 5.4 is not ruled out.
  A pair that lived refused nearly every request:
  nothing collects a burst that was live at the last collection and dropped after it,
  and these processes do not call `Reclaim`
  ([measured](research/2026-11-30-pressure-level-and-reclaim.md)).
  A share of the limit for each process, set as its `GOMEMLIMIT`, bounds each one without coordination,
  because the Go runtime layer counts only the process's own memory:
  what the runtime has mapped, written or not, less what it released.
  It does not count memory outside the Go runtime, so the shares must leave room for that.
  The margin is of the total, not of the share, so with shares it has to be small:
  a share of 40% with the default margin of 20% leaves a process at most 20% of the limit.
  With shares of 40% and a margin of 5%, the same pair was never killed in 80 runs
  ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md)),
  nor in 200 more with the free heap alone ([measured](research/2026-11-28-spare-memory-under-retained-growth.md)).
  A share has to be chosen before a process starts, so it needs the number of processes to be known.
  Where processes come and go, as the plugins of the first consumer do, no share can be set;
  a limit that follows the room needs none, and was measured and not adopted, see open question 16.
  A busy process cannot use the share of an idle one.
  By the owner's decision there is no coordination across processes: the shares are the remedy.
  Where the requests in flight exceed what the margin covers, no setting of one guard helps
  ([measured](research/2026-12-02-memory-limit-that-follows-the-container.md)):
  three processes of 4 goroutines that each ask for 16 to 32 MiB at once, in 256 MiB,
  were killed in 19 to 20 of 20 runs with any margin, with reservations and with a limit that follows the room.
  Two such processes that reserve are killed across processes
  ([measured](research/2026-12-03-large-requests-from-several-processes.md)):
  each guard kept its own process within its budget, and both read the same room.
  In one kill the two had admitted 74 and 75 MiB within 12 ms, each under a budget of 79 MiB, against a room of 131 MiB.
  One process that reserves, with the 8 goroutines of the two, was not killed in 40 runs.
  The rule above held where it was tested.
  With at most 0.63 of the margin in flight in the other process,
  the reserving pair was refused in every run and not killed,
  in 80 runs of 5 s and in 20 of 180 s;
  with 1.25 at the worst and 0.94 on average, in none of the 120 runs of 5 s in which it went on admitting
  and in none of 10 of 180 s;
  with 2.5, in 19 of 20 runs of 180 s.
  It held with more processes as well
  ([measured](research/2026-12-04-calls-that-help-under-stress.md)):
  3 processes and 10, in 1 GiB, with 0.62 to 0.63 of the margin for the others of a process to admit in an interval,
  were refused thousands of times each and not killed in 20 runs of 180 s of either, on both kernels;
  with 2.5 times the margin 17 of 20 runs were killed, 16 of them as the processes started together
  and one at the end of a pause of 63 s.
  A pair above the margin that does not call `Reclaim` pauses and is killed when the room opens:
  see open question 20.
  So the program bounds what each process can admit within an interval:
  over the other processes it has to add up to less than the margin.
- A mount placed after the levels were resolved.
  The mounts are checked when the levels are resolved and not again while the path stays the same.
  A mount over one file of a level is then read by a guard that reopens its files,
  and is not read by one that keeps them open;
  a mount over a directory does not reach a kept directory descriptor at all, and is found when the levels are next resolved
  ([measured](research/2026-11-26-mount-id-and-kept-descriptors.md) on 5.4 and 6.8, with bind mounts placed by root on the node).
  It takes the right to mount inside the process's mount namespace.
  In an hour of `exec`, limit changes, restarts of a second container and reloads of systemd,
  no such mount appeared in any environment measured, at 100 ms
  ([measured](research/2026-11-28-mount-observer.md) on 5.4 and 6.8).
- A cgroup replaced under an unchanged path between two samples.
  cgroup v1 lets a directory be renamed, and cgroup v2 refuses it
  ([measured](research/2026-11-28-cgroup-replaced-under-path.md) on 5.4 and 6.8).
  On cgroup v1, when a cgroup is renamed away, a new one made under its name and the process moved into it,
  the path the process reads is the same,
  and a guard reads the old cgroup through what it keeps,
  whether it keeps its files or reopens them from the kept directory.
  Nothing it reads tells it, and nothing resolves again.
  Once the old cgroup is removed, a kept file gives `ENODEV` and a file opened from the kept directory gives `ENOENT`,
  so the guard resolves again and reaches the new cgroup by path;
  the same holds on either version for a cgroup removed and made again.
  By the owner's decision this is closed on cgroup v1 when the process's own level is visible:
  every sample, after its reads, requires `tasks` of that level to list the process's main thread,
  whose cgroup is the one `/proc/self/cgroup` names, and resolves again when it does not.
  `cgroup.procs` would not do, since it lists a process while any of its threads is in the cgroup.
  With the check the guard read the new cgroup on the first sample after the move, and without it the old one
  until the old one was removed ([measured](research/2026-11-28-guard-follows-a-renamed-cgroup.md) on 5.4).
  It stays open when the process's own level is hidden and a visible level above it is replaced,
  and for a move made after the check of a sample.
  The root is not asked: the real root cannot be renamed,
  and a process moved out of the root of its cgroup namespace sees a path with `..`, which no resolution accepts (read).

## cgroup files

| | cgroup v2 | cgroup v1 |
|---|---|---|
| path | the `0::` line of `/proc/self/cgroup`, plus mountinfo | the line of the `memory` controller, plus mountinfo |
| mount | see [Resolving the cgroup directory](#resolving-the-cgroup-directory) | the same |
| limit | `memory.max`; `max` means no limit | the lesser of `memory.limit_in_bytes` and `hierarchical_memory_limit` at every level; see [Arithmetic](#arithmetic) for "no limit" |
| usage | `memory.current` | `memory.usage_in_bytes` |
| page cache | `inactive_file` in `memory.stat` | `total_inactive_file` in `memory.stat` |
| kill count | `oom_kill` in `memory.events` | `oom_kill` in `memory.oom_control` ([measured](research/2026-11-25-k8s-1.23-pod-visibility.md) on 5.4; other kernels unverified) |
| root cgroup | the real root has no `memory.max` or `memory.current` (measured on 6.17 and 6.8); the root of a cgroup namespace has them, and `/proc/self/cgroup` reads `0::/` there (measured on 6.8) | the files exist, with no limit and the usage of the whole machine ([measured](research/2026-11-25-k8s-1.23-pod-visibility.md) on 5.4) |
| ancestor limits apply | always | only when `memory.use_hierarchy` of the root is 1 (measured on 5.4) |

`automemlimit` v0.7.4 fails on a covered mount on both cgroup versions and v0.7.5 on cgroup v1;
v1.0.2 resolves it on both ([measured](research/2026-11-25-automemlimit-real-kernels.md) on 5.4 and 6.8).
That run shows a later mount changes what is read; it does not show which entry a resolver should pick.

systemd writes `MemoryMax=` to `memory.max` and `MemoryHigh=` to `memory.high`.
A service's limit is on the leaf and a slice's limit is on an ancestor, so walking up on the host covers both.
oomori does not read `memory.high`; see [Headroom](#headroom).

Every read is bounded, and a file larger than its bound is an error:
a parse of the part that fitted could drop the line that matters.

| File | Bound |
|---|---|
| `/proc/self/mountinfo` | 16 MiB |
| `/proc/self/cgroup` | 256 KiB |
| the `fdinfo` of an open file, `memory.stat`, `/proc/meminfo` | 64 KiB |
| `cgroup.controllers` | 4 KiB |
| `tasks` of cgroup v1 | 1 MiB |
| a file that holds one value: the limit, the usage, `memory.use_hierarchy` | 128 bytes |
| a size given by the caller, in the variable or an option | 64 characters |

The bounds are far above what was recorded on the target kernels:
the whole `mountinfo` of the 6.8 node, with 81 mounts, is 26 KiB, and its `memory.stat` is under 1 KiB
(the fixtures under `internal/cgroup/testdata/`).

## Reservations

One atomic number holds the available amount, `budget − held`.

Each guard keeps its own account.
Two guards in one process do not see each other's reservations:
what one holds is subtracted only by that one, and the other sees the memory only once it is written and sampled,
so both can admit against the same room.
Each also runs its own sampler and its own calls to return free memory, which act on the whole process.
A process creates one guard and shares it among its callers.
oomori keeps no guard of its own for the process, by the owner's decision:
the application creates the guard, passes it to the libraries that use it, and closes it.
A default guard would need rules for who configures it, how it reports an error, who may close it,
and what becomes of live reservations when another replaces it; it would come with a plan of its own.

- `TryReserve(n)` loads the number, fails when it is less than `n`,
  and otherwise swaps in the number minus `n`; it retries when the swap loses.
  The test and the subtraction are one step, so two callers can never both pass against room that only one of them fits in.
- `Release` does not give the amount back at once.
  It adds it to a second atomic number, `pending`.
- The sampler, when it starts a sample, takes what is in `pending`.
  When that sample is published it adds to the available amount, in one step,
  the change in budget plus what it took.
  A sample that fails puts what it took back into `pending` and publishes nothing.

So an amount stays in `held` from the reservation until a sample that began after its release is published.

A caller releases once the memory it reserved for has been written.
For a buffer that is allocated and then filled, the usual case of the first consumer, that is straight after the fill.
A caller that cannot tell when its memory was written releases when the work that needed it is done,
which is as safe and costs room, as below.
It also releases when it gives the allocation up.
Then the sample that returns the amount has read the kernel after the memory was charged:

- reserve 80 with 100 available, allocate, fill, release before the next sample:
  the 80 stays held, and a second request for 80 is rejected until a sample has seen the usage;
- reserve 80 and allocate late: the 80 stays held across every sample in between.

A release that comes before the memory was written is the blind spot named under [Known blind spots](#known-blind-spots):
the kernel has not charged it, so the next sample does not see it.

The cost is that released room comes back only once per sampling interval,
so the bytes admitted within one interval cannot exceed the budget, even when the memory is freed at once.
Between the first write and the release the amount is counted twice, in usage and in `held`.
Releasing straight after the fill keeps that to about one interval;
holding the reservation to the end of the work keeps it for as long as the work runs.
That is the conservative side; open question 2 says what it costs.

A `Reservation` has one owner at a time.
It may be handed to another goroutine, and the owner calls `Release`;
two goroutines releasing the same variable at once is a caller's error.
It holds no atomic field, so copying it is not flagged by `go vet`, and releasing two copies is likewise a caller's error.

Calls to `Reserve` that do not fit wait in one line, in the order they arrived.
A published sample hands the room it gives back to the line first, in order,
before it adds what is left to the available amount.
A waiter that the room given back does not cover takes the rest out of the room that was there, in one compare-and-swap,
while the room given back is still out of every other caller's sight:
it cannot lose that part to a `TryReserve` that runs between two steps.
The line is served in order,
so a large request is not lost to small ones that come back faster;
it stops at the first waiter that does not fit,
and passes over a waiter larger than the whole budget, which would otherwise hold the line.
A waiter that gives up, by its context, lets the ones behind it take the room there is at once.
A `Reserve` that finds others waiting joins the line even when its request would fit.
`TryReserve` never waits and is not held back by the line.
With 2000 waiters of 10 bytes against a budget of 10000 and one of 1000 bytes among them,
the large one was admitted within 3 published samples of joining the line in every run
([read](research/2026-11-27-admission-design-alternatives.md) and the test `TestReserveFairness`).

There is one sampler goroutine.
It alone takes samples, on its timer and on request, so samples never overlap and never finish out of order.
How a finished sample is published is under [Sampling and states](#sampling-and-states).

## Sampling and states

`New` validates its options and the environment, resolves the cgroup directory and takes one sample before it returns.
It returns an error when any of these fails, so no query ever runs before a first sample.

`New` without options uses a sampling interval of 100 ms and a stale age of 10 intervals, both by the owner's choice;
it uses a safety margin of 20%, kept by the owner after plan 004, and no threshold for large reservations.

A sample is complete only when every read it needs succeeded.
An incomplete sample publishes nothing and does not move the time of the last success.
The time of a sample is the moment it began.
A sample that completes more than the stale age after it began is discarded like a failed one:
readings that old must not make the guard healthy again.

Every sample re-reads `/proc/self/cgroup`.
The mounts are checked once, when the levels are resolved, and a sample does not repeat the check.
What a resolution yields, the kept descriptors and which levels are visible, is installed only by a sample that succeeds.
A sample resolves the levels again, mount ID test included, in six cases only:
when nothing is installed; when the version or the path in `/proc/self/cgroup` differs from the baseline's;
when a directory or file can no longer be opened or read through what is installed;
on cgroup v1 when `tasks` of the process's own level no longer lists the process's main thread,
as under [Known blind spots](#known-blind-spots);
on cgroup v2 when a level that had no memory controller lists one;
and on cgroup v2 when a level taken for the real root has a `memory.max`.
A sample that resolves again first drops every kept descriptor, and a failed sample installs nothing,
so once a sample that resolved again has failed, every sample resolves again until one succeeds.
A sample that fails without having resolved again leaves what is installed in place.
A sample resolves again at most once; it then starts its readings over, and fails if the second attempt fails too.
A mount placed after the levels were resolved is not looked for, and neither is a cgroup replaced under the same path;
both are named under [Known blind spots](#known-blind-spots).

Checking once is the owner's decision of 2026-12-05; it was a direction from 2026-11-26 until then.
The opens and reads of each rule were measured, on three levels:
checking every file on every sample and resolving on every tenth takes 83 system calls and 37 µs a sample,
and checking once takes 44 and 21 µs
([measured](research/2026-11-26-sample-cost-by-check-level.md) on 6.17, not a target kernel).
That probe does the input and output of each rule and not its parsing or comparisons, so the times are a low estimate.
With the comparisons done, on 5.4 and 6.8, the stricter rule takes 70 µs a sample on a node and 25 µs in a container,
and 160 µs on a node with about 1100 lines of `mountinfo`, because a resolution reads that file twice;
checking once takes 27 µs or less in each case
([measured](research/2026-11-26-sample-cost-target-kernels.md)).
The most is 0.16% of one processor at 100 ms, so cost does not decide; checking once needs fewer rules.
Plan 003 observed, under a stated set of operations, whether the mounts a guard depends on change while a process runs.
In an hour on each target kernel, in every environment measured, they did not
([measured](research/2026-11-28-mount-observer.md)).
Two side effects were found.
The renamed cgroup on cgroup v1 is closed by the check of membership under [Known blind spots](#known-blind-spots).
The options of the cgroup2 superblock, which a mount of cgroup2 elsewhere on the machine can change,
failed the one resolution whose two reads of `mountinfo` straddled the change;
the comparison now leaves them out, as under [Resolving the cgroup directory](#resolving-the-cgroup-directory).
Neither sends the rule back; checking on every sample would have met the options more often, not less.
If another side effect sends the rule back, it goes back to the stricter one.
Under it a file is checked against its directory's mount wherever it is opened:
on every sample when files are reopened, and at each resolution when they are kept.
A file found off that mount makes the sample resolve again at once, within its one attempt,
and the levels are resolved again every 10 samples in any case.
The tests of a file covered while a second mount shows the level, and of a cover found within 10 samples, come back with it.

When the levels are resolved again, a running guard does not lose terms silently.
The baseline is the last successful sample: the path of the process and the cgroup path of every visible level,
whether or not the level gave a reading.
A level is the same level whichever mount shows it.
A sample fails when a level of the baseline that is still on the process's path, as its own cgroup or one above it, is not visible;
and when the path changed and the process's own level is not visible.
Between them these cover a guard that had visible levels and now has none.
A failed sample never becomes the baseline.
The files of a level are opened anew for each sample, relative to the level's verified directory descriptor.
Keeping the files themselves open was built and measured, and is not adopted; open question 5 has it.
A kept file descriptor stays on the mount it was checked on, so a mount placed over its name later does not change what it reads
and a kept descriptor of the limit file, the usage file and `memory.stat` returns the current value on each `pread`
([measured](research/2026-11-26-mount-id-and-kept-descriptors.md) on 5.4 and 6.8, cgroup v1 and v2).
A kept descriptor of a file of a cgroup that was removed fails its read with `ENODEV`,
and one of `tasks` on cgroup v1 did not show a process moved in or out at the first read after the move,
where the file opened anew did
([measured](research/2026-12-06-cgroup-files-kept-open.md), the first on 5.4 and 6.8, the second on 5.4).
The check of a file against its directory's mount is made when the levels are resolved, not when a sample opens the file again.

| State | Entered when | Queries |
|---|---|---|
| healthy | the last sample succeeded | answered from the number |
| degraded | the last sample failed, and the last success is recent enough | answered from the number, which only falls: nothing released comes back |
| stale | the last successful sample began longer ago than the stale age | by policy: rejected, which is the default, or admitted without accounting |
| closed | `Close` was called | rejected |

A query cannot read a clock within its cost, and a sampler blocked in a read cannot report on itself.
So a watchdog, separate from the sampler, wakes once per interval and compares the time of the last success with the clock.
It therefore finds staleness up to one interval late.

Queries load the state and the available amount as atomic values and take no lock.
The three writers of the state, which are the sampler when a sample ends, the watchdog and `Close`,
take one mutex for the few instructions of the change, never while reading a file:

- **A sample succeeded.**
  If the state is closed, what the sample took goes back to `pending` and nothing else changes.
  The clock is read under the mutex: a sample that began longer ago than the stale age takes the branch for a failed one.
  Otherwise, in this order: the available amount gets the change in budget plus what the sample took, once;
  the budget, the time of the last success and the statistics are stored; the state becomes healthy; waiters are woken.
  A query that sees healthy therefore sees the new amount.
- **A sample failed**, or took longer than the stale age.
  What it took goes back to `pending`, the error is recorded, a healthy state becomes degraded,
  and callers waiting for a requested sample are woken.
- **The watchdog** reads the clock and the time of the last success under the mutex, and finds the success too old.
  Unless the state is closed or already stale, it becomes stale and every waiter is woken.
- **`Close`** makes the state closed and wakes every waiter.
  It then stops the goroutines and waits for them, outside the mutex.
  A goroutine that wakes for a sample or a collection after that begins none.

Nothing leaves closed, and only a successful sample leaves stale.

Under the stale policy that admits, a request is admitted without touching the available amount and gets a zero `Reservation`.
Nothing was subtracted, so nothing comes back when it is released, and the first sample after recovery finds the accounts intact.
What was admitted that way is tracked nowhere: if it is allocated only after recovery, no account holds it until a sample sees the usage.
That is the price of the policy, and the reason it is not the default.

The statistics report the state, the time of the last success, the last error and the number of failures in a row.
A sample moves what was released from `pending` to its own account under the mutex, where the statistics read both:
they find an amount once, and never twice or gone.

## Large allocations

A `Reserve` of at least a threshold size first asks the sampler for a fresh sample, waits for it, then goes through the normal step.
This applies to `Reserve` only, after the size, the state and its context were checked.
`TryReserve`, `Available` and `CanAllocate` never read a file and never wait, whatever the size:
a wait belongs to the call that takes a context, by the owner's choice.

A request is satisfied by the first sample that began after it arrived.
Requests that arrive while a sample is running therefore share the next one:
64 at once cost one sample, or two when one was already running.

The wait ends when that sample is published or fails, when the state becomes stale or closed,
or when the context is done.
A read of a cgroup file cannot be given a deadline, so the sampler itself can block for as long as the kernel does;
the watchdog bounds the wait at the stale age.
A failed sample leaves the request to be judged on the number as it stands.
A `Reserve` that still does not fit after its fresh sample waits for the regular ones; it asks for a sample once.

A threshold of 0 means off, and that is the default:
the path runs only for a size at or above a threshold greater than 0.
Plan 004 measured nothing that calls for one, so it stays off.

## Pressure level

`Level` returns normal, low or critical, by one atomic load: it costs what `Available` costs.
The sampler computes the level from the budget of each published sample:

- critical when the budget is at or under 0, and left only once the budget is above the hysteresis;
- low when the budget is under the low threshold, and left only once the budget reaches the threshold plus the hysteresis;
- normal otherwise.

The threshold is 10% of the total and the hysteresis 2% by default, set by `WithLowLevel` and `WithLevelHysteresis`;
a threshold of 0 leaves two levels.
Each is a fraction of the total of the same sample, so a limit that changes moves the thresholds with it.
One sample can take the level from normal to critical and back.

The level reads the budget, not the available amount:
what is held in reservations does not move it, so a guard whose whole budget is reserved reads normal while `CanAllocate` refuses.
A caller that reserves reads both.
A sample that fails keeps the level, and so do a stale and a closed guard:
that the guard cannot sample is in the state, which `Stats` reports, and is not a level.
On a platform without support the level is normal.

The guard does not push the level.
A process that holds memory it could shed while it makes no query reads the level in a loop of its own.

Processes in one cgroup read the same room, so they turn low together, a small one as soon as a large one.
A rule that puts a process at low once the budget is under a fifth of what its own runtime uses was measured beside it:
the largest process shed alone at first and the queues ended equal.
The owner kept the one threshold on 2026-12-01.

Measured on both target kernels ([report](research/2026-11-30-pressure-level-and-reclaim.md)):

- Under steady growth the level turned low the threshold divided by the rate before the first refusal:
  in 1 GiB with the defaults, 10 s at 10 MiB a second, 2 s at 50 and 0.5 s at 200.
  Usage that crosses the band of low between two samples leaves no sample at low:
  the level went from normal to critical at 2 GiB a second sampling every 100 ms,
  and at 410 MiB a second sampling every 500 ms
  ([report](research/2026-12-04-level-that-skips-low.md)).
  No process skipped low where the band was twice the growth in an interval
  ([measured](research/2026-12-05-remedies-for-a-level-that-skips-low.md)); open question 15 has it.
- Three processes in 1 GiB whose queues grew by 40, 10 and 5 MiB a second,
  and that dropped a tenth of a queue and called `Reclaim` whenever the level was not normal,
  were never refused and never read critical.
  Dropping on a refusal instead, each was refused 650 to 2 150 times in 90 s.
  Shedding by the level took 7% to 8% more processor time.

## Reclaiming after shedding

Memory a process dropped counts as used until a collection, so a process that has shed goes on reading no room.
`Reclaim(ctx)` asks the guard for one collection and a return of free memory, `debug.FreeOSMemory`,
and waits until a sample that began after the collection ended is published.
Each sample notes how many collections had ended when it began, so a caller is served by the first such sample,
whether or not another collection ended while it ran.
It reports the available amount, whether it collected, and how long to wait before a call can collect again.
It is not a query: it waits, and it makes the runtime collect, so the rules of the query path do not cover it.

- The collection runs on the goroutine that makes the guard's own calls to return memory, never on the caller's.
  That goroutine runs under `WithoutFreeOSMemory` too, which stops only the calls the guard makes on its own.
- Callers that arrive before the collection begins share it.
  A caller that arrives while a collection runs does not: what it dropped may survive a marking that already began.
  It returns at once, without a collection.
- A collection that was asked for starts no sooner than one interval after the last call ended,
  whoever asked for that call,
  nor than 20 times as long as the last call made for a `Reclaim` took:
  one that a `Reclaim` waited for, or one the guard made up for a caller it had refused.
  A caller inside that time returns at once, without a collection, with the time that is left.
  A call the guard made on its own holds `Reclaim` back for the interval and no longer:
  what the caller dropped may be newer than that call.
  The longer gap after calls that did not help spaces the guard's own calls only.
- A caller that was refused is owed a collection:
  the guard makes one, once, at the first published sample after the time is over, whether or not the caller asks again.
- A collection that `Reclaim` asked for is judged like any other:
  when it lowered what the runtime holds by less than a hundredth of the total, the gap of the guard's own calls doubles.
- The wait ends with the context, and with `ErrStale` or `ErrClosed` when the guard becomes stale or closed.
  `Reclaim` returns `ErrStale` on a stale guard under either policy: there is no sample to report the room from.
  A sample that fails does not end the wait; the next one that succeeds does.
- On a platform without support it returns the largest `int64` and no error, without a collection.

An object dropped after the collection began can survive it (read), so the caller drops first and calls after.

`Reclaim` is for a process that has shed, not a way to try a refused request again
([measured](research/2026-12-02-memory-limit-that-follows-the-container.md)).
Two processes in 256 MiB whose 4 goroutines each ask for 16 to 32 MiB at once, and call `Reclaim` after a refusal,
were killed in 20 of 20 runs when they asked with `CanAllocate` alone, and in 5 to 11 of 20 when they reserved.
Each guard kept its own process within its budget, and the two together admitted more than the room both had read:
in 14 of 21 kills that shows in the 50 ms before the last admission
([measured](research/2026-12-03-large-requests-from-several-processes.md)).
One process that reserves, with the same 8 goroutines, was not killed in 40 runs.
Without the call the same processes were killed in 0 to 8 of 20 runs of 5 s,
admitting nearly nothing after their first requests,
and in 39 of 40 runs of 180 s; see open question 20.
Three processes that shed by the level and then called `Reclaim` were never killed and never refused.

Measured on both target kernels ([report](research/2026-11-30-pressure-level-and-reclaim.md)), with 192 MiB dropped beside 128 MiB kept in 1 GiB:

- Dropped as buffers of 1 MiB or as one run of objects of 64 bytes, one call reported all of it.
  It held its caller 2 to 17 ms beside bytes, about 50 ms beside 128 MiB of pointers on one processor,
  and 107 to 202 ms beside them under 300 millicores.
- Dropped as every other one of the small objects, it reported no more room:
  each page still holds a live object, so the runtime returns none.
  The runtime allocated the same objects again into the freed slots, without growing.
  A caller cannot learn from the guard that such a drop worked.
- Which end of a queue is dropped does not decide it; what was allocated between its objects does
  ([measured](research/2026-12-04-what-is-seen-after-a-drop.md)).
  The oldest tenth and the oldest half of a queue of 192 MiB of such objects, allocated alone,
  were reported in full, and the usage of the container fell by as much.
  With an object that stays live allocated after each of the queue's, neither was reported and the usage did not fall;
  as many objects allocated again did not raise it.
  The call held its caller 51 to 130 ms under one processor and 191 to 499 ms under 300 millicores,
  with 320 to 512 MiB live before the drop.
  Fewer live objects between were not measured:
  the runtime keeps objects of 64 bytes 128 or fewer to a span of 8 KiB (read),
  and a span with one live object is not returned.
- After calls of the guard's own, the first `Reclaim` collected in 50 of 50 runs,
  28 to 40 ms after the drop beside bytes on one processor,
  and 0.7 to 0.8 s beside 512 MiB of pointers under 300 millicores
  ([measured](research/2026-12-01-net-backoff-and-reclaim-gap.md)).
  While any call of the guard held `Reclaim` back for 20 times its length, the first call collected in 5 of 50,
  and the caller waited up to 15 s.

## Total and available memory

```go
// Neither function needs a Guard.
func TotalMemory() (uint64, error)     // the most the process can use
func AvailableMemory() (uint64, error) // how much is left now
```

Both share the path resolution and the limit reading of the sampler; there is one implementation.
Both read files on every call and are not meant for a hot path.
A call resolves the levels afresh, reads them and closes every descriptor; nothing is kept between calls.
The bound in the environment is validated before any file is read, so a bad value is an error whatever the cgroup holds.
The hot path uses a `Guard`.

### TotalMemory

It returns `total` as [Headroom](#headroom) defines it:

```
TotalMemory = min(MemTotal, limit_i of every limited level, bound)
```

- It always returns a concrete number.
  With no cgroup, with an unlimited cgroup, or with a limit above the memory of the machine, it returns `MemTotal`.
  It returns an error when a read or a parse fails, when the directory cannot be resolved,
  and when the environment variable for the bound holds something it does not accept.
- Its signature is that of `memlimit.Provider`, so it plugs in without oomori importing `memlimit`:

  ```go
  // Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
  memlimit.Set(
      memlimit.WithProvider(oomori.TotalMemory),
      memlimit.WithRatio(0.85),
  )
  ```

- `memory.high` is not counted, by the owner's decision; see [Headroom](#headroom).
- It has the blind spots listed above.

What it adds over `automemlimit` v1.0.2
([measured](research/2026-11-26-oomori-beside-automemlimit.md) in fifteen scenarios on each target kernel):
it returns the memory of the machine when there is no limit, where `FromCgroup` returns an error,
and it caps a limit above the memory of the machine.
v1.0.2 was right in every scenario where the limit can be read, so the function adds no reading it gets wrong.
`memlimit` has a fallback of its own for the first point,
and with it v1.0.2 returns the same number as `TotalMemory` in every scenario but one:
a limit of 64 GiB on a machine with 4 GiB, which the fallback returns as it is.
So for the total alone v1.0.2 with its fallback would have been enough, except for that cap.
The source of the fallback also hides a parse error behind it
([read](research/2026-11-25-automemlimit-versions.md)); no scenario produced one.
On cgroup v2, in the scenarios where only a parent has the lower limit, every column is too high, `TotalMemory` included:
that is the blind spot the bound of the caller is for, and the comparison did not set it.
The function costs little either way, because the sampler needs the same path resolution to read usage.

### AvailableMemory

It returns `rawAvailable` as [Headroom](#headroom) defines it: no safety margin, no reservations, no Go runtime layer.
It is 0, not an error, when a level is already at or over its limit.

Both functions return `uint64` while `Guard.Available` returns `int64`.
That is deliberate.
The guard's value can be negative after the margin and the reservations are subtracted,
and how far below zero it is carries information.
The two functions return amounts that clamp at zero.
How far a level is over its limit is not carried into the budget either: the headroom of that level is 0.

The implementation oomori replaces computed "free" as the Go runtime limit minus the cgroup working set.
`AvailableMemory` has a different meaning, so a consumer that migrates must not treat the two as equal.

### A limit supplied by the caller

On cgroup v2 a process whose mount shows only its own level finds no report of an ancestor's limit,
under Kubernetes, Docker or Podman alike.
A container whose own limit is the tightest one does not need this.
It is the optional safe path for a container without a limit, or under a parent with a lower one.

The caller can give oomori an upper bound in two forms, and may use both:

- the option `WithMemoryLimit(bytes uint64)` when a guard is created,
  or `WithMemoryLimitString(size string)`, which takes a size in the form the variable takes;
- the environment variable `OOMORI_MEMORY_LIMIT`,
  which also reaches `TotalMemory` and `AvailableMemory`, since they take no arguments.

The variable holds a size: a whole number in base 10, with no sign or space, and optionally a unit after it.
Units are matched without regard to case.

| Unit | Multiplies by | Example |
|---|---|---|
| none, or `B` | 1 | `536870912`, which is what the Kubernetes downward API writes |
| `Ki`, `Mi`, `Gi`, `Ti`, each also with a final `B` | a power of 1024 | `512Mi`, `512MiB` and `512mib` are 536870912 |
| `K`, `M`, `G`, `T`, each also with a final `B` | a power of 1000 | `512M`, `512MB` and `512m` are 512000000 |

The owner chose this grammar.
Kubernetes reads `M` as a power of 1000 and Docker reads `512m` as a power of 1024
(read: `k8s.io/apimachinery` v0.36.4, `docker/go-units` v0.5.0).
oomori takes the smaller of the two readings, because the value is an upper bound and a bound that is too low is the safe error.
With case ignored `m` is mega; the lowercase `m` of Kubernetes, thousandths, cannot be written.
A fraction such as `1.5Gi` is an error, and so are any other unit, a unit with no number,
and a product that overflows or is above 2^60 bytes.

Unset or empty means no bound.
Anything else, 0 included, is an error from `New`, `TotalMemory` and `AvailableMemory`; it is never ignored.
Each option rejects 0 the same way, and a size that does not parse is an error from `New`.
An empty string given to `WithMemoryLimitString` does not parse:
only the variable reads empty as no bound, and an option that was passed never means none.
When several options give a bound the least applies, whatever their order.
The two functions read the variable on every call, and a guard reads it once, in `New`.

Every bound is an upper bound, so oomori takes the least of what it reads, the variable and the options.
A bound never raises a limit that was read.
[Headroom](#headroom) has the equations: the bound is one more term of the total,
and for the available amount it is one more level whose usage is that of the process's own level.
The two are different formulas.
With 900 MiB of raw availability, a bound of 500 MiB and a working set of 400 MiB,
the total is capped at 500 MiB and the available amount is 100 MiB, not 500.

The bound corrects the total and nothing else.
The room left stays optimistic: what the bound describes is shared with other containers,
and their usage is still not visible.
Only the safety margin covers that.

The variable gives a guard and the two functions the same bound.
It does not make their numbers equal: the guard also subtracts the margin, the Go runtime layer and what is held.
A guard given the bound only as an option uses a bound the two functions cannot see.

In Kubernetes the pod can pass `limits.memory` through the downward API.
For a container without a limit the kubelet then gives the allocatable memory of the node,
which is below the limit of `kubepods.slice`
([measured](research/2026-11-25-k8s-reserved-memory.md)).
A pod created straight after the kubelet restarted with a changed reservation was once handed the value from before the change,
512 MiB too high ([measured](research/2026-11-26-downward-api-after-kubelet-restart.md) once on 5.4 with Kubernetes v1.23).
The value is fixed for the life of the container, so a bound from the downward API is only as current as the pod.

## Go runtime layer

The sampler reads the Go runtime through `runtime/metrics`.
The formula uses four: `/gc/gomemlimit:bytes`, `/memory/classes/total:bytes`,
`/memory/classes/heap/released:bytes` and `/memory/classes/heap/free:bytes`.
Three more are read for the guard's own calls to return memory:
`/memory/classes/heap/objects:bytes` and `/gc/heap/live:bytes` for the estimate of the garbage,
and `/gc/cycles/total:gc-cycles` to see a collection.
The memory counted against the limit is total minus released, as `runtime/debug.SetMemoryLimit` documents (read).

`go:linkname` is not used ([study of go-rtml](research/2026-11-24-go-rtml.md)).
If sampling turns out to lag too far behind a burst, the remedies are a shorter interval
or a synchronous `metrics.Read` for a large allocation.
With every allocation reserved first, the runtime grew little beyond what was reserved between two samples
([measured](research/2026-11-27-go-runtime-under-bursts.md)).

Memory a program dropped stays mapped and resident until the runtime collects it and returns it to the system,
so the kernel terms count it as used.
The guard adds back what of it is spare, where the Go runtime layer binds first: the free heap once a collection made it free.
A dropped object counts as used until a collection.
The rest of this section was measured before the spare memory was counted, unless it says otherwise.
A `Reserve` that waits allocates nothing, so nothing triggers a collection,
and a line can wait until the runtime's forced collection, about two minutes away
([measured](research/2026-11-27-go-runtime-under-bursts.md)).
`TryReserve` starves the same way: the guard stops admitting at its budget,
below the heap size at which the runtime would collect, with `GOMEMLIMIT` unset or set to 75% or 90% of the limit,
so dropped buffers stay in the heap; a burst in a scope of 256 MiB was admitted about 8 times in 5 s
([measured](research/2026-11-28-oom-kill-rates.md) on 5.4 and 6.8).
`runtime.GC()` alone did not help then: the memory it collected stayed mapped as heap free, which counted as used.
While the objects since the last collection counted as spare,
a waiting `Reserve` with `GOMEMLIMIT` set did not stall without the calls below,
and with a cgroup limit only it still did
([measured](research/2026-11-28-guard-with-spare-memory.md) on 5.4 and 6.8);
that rule was dropped by [plan 006](plans/006-spare-memory-under-retained-growth.md),
and with `GOMEMLIMIT` set and the calls off a waiting `Reserve` stalls again for about two minutes
([measured](research/2026-11-29-guard-with-bound-spare.md) on 5.4 and 6.8).
So the guard calls `debug.FreeOSMemory()` itself, by the owner's decision on by default,
on a goroutine of its own so that a long collection never holds a sample back, and then asks for a fresh sample.
It calls in three cases:

- when a published sample leaves less available than the garbage the runtime is estimated to hold,
  the heap objects beyond the live heap of the last collection and the free heap,
  and that is at least a hundredth of the total;
  the sampler sees this with no help from the query path, so `CanAllocate` and `TryReserve` are covered alike;
- as a net, when a published sample leaves less available than every heap object and the free heap,
  that is at least a hundredth of the total, and no collection has completed for the net's wait.
  The wait is 30 s; it doubles after each call the net asked for, up to 2 minutes,
  and returns to 30 s at a sample that is not short of that room.
  Up to half the wait is added, by a share drawn for each collection seen,
  so that the processes of one container do not call together.
  Two minutes is the time after which the Go runtime collects by itself (read, `forcegcperiod`),
  so past it the net adds a collection only where the runtime makes none, which is with `GOGC` off;
- when the first waiter in line has waited through two published samples.

`WithoutFreeOSMemory` turns all three off.
The estimate can be too low and too high.
An object that was live at the last collection and dropped since reads as live until the next one,
so a cache dropped whole is not in the estimate, and only the net or a waiter finds it;
a program that allocates nothing more is told of the room when the net next asks,
its wait after the last collection, or the gap when that is longer,
or when the runtime's forced collection shows the cache as free heap.
An object made since the last collection and still in use reads as garbage,
so a call for the estimate can find nothing to return.
The call is a full collection that returns every free page of the process,
and later allocations fault those pages in again.
A call over a live heap rich in pointers takes the processors the marking needs:
at two processors about 0.5 s for 4.5 GiB and 1 s for 9 GiB, against about 20 ms over buffers of up to 16 GiB
([measured](research/2026-11-27-free-os-memory-large-heap.md)),
and under a CPU quota of 300 millicores about 0.2 s of wall time for 128 MiB
([measured](research/2026-11-29-sampler-under-cpu-quota.md)).
So the calls are spaced, and the three cases share one gap:

- None is asked for while one runs, and a call starts no sooner than a gap after the last one ended,
  the call for a waiter like any other.
  The gap is one interval, and at least 20 times the wall time the last call took.
  That is a spacing, not a bound on the processor time: a call can use more than one processor.
- The ceiling bounds the doubling and not the 20 times: after a call of 2 s the next is 40 s away.
- The gap doubles, up to a ceiling of 30 s that `WithMaxFreeGap` can lower,
  after each call the guard made on its own, for its estimate of the garbage or for a waiter,
  whether or not the call helped.
  Processes held at the margin, whose calls help every time, would else call at the least gap for as long as they are held.
  A call that the net or a `Reclaim` asked for does not double it for having been made.
- A call is judged by what the runtime holds from the system, its total less what it released.
  When the call did not lower that by at least a hundredth of the total, the gap doubles, whoever asked for the call;
  after such a call that the net asked for, the gap is the ceiling at once.
  The room is no measure of a call: it also rises when another process in the cgroup lets go.
  What the runtime released is none either: it also rises when the heap grows into memory not yet backed.
- A call that helped does not return the gap.
  It returns to one interval once there has been no call and no short sample for as long as the gap is:
  short of the estimated garbage, or with a waiter that has waited two samples.
  One sample that is not short does not return it: after a call that helped the estimate is next to nothing.
- An admission does not change the gap.

Measured on both target kernels while the net called every 30 s ([report](research/2026-11-29-calls-to-return-memory.md)),
and before the gap doubled after a call that helped:
a load that stays at the margin now gets one call in 30 s once the gap has grown (open question 19).
What the net that backs off changed is in the list after this one:

- Over a live heap rich in pointers that leaves no room for any request, under 300 millicores,
  the guard made 6 calls in 3 minutes, all for the net.
  The scope used 4% to 5% of its quota with 192 MiB live in 256 MiB and 8% to 12% with 768 MiB live in 1 GiB.
  The rule before, which called whenever the room was short of every heap object and judged a call by the room,
  made 111 to 140 calls and used 22% to 28%, and 47% to 56% in 1 GiB.
- A steady load over byte slices, paced at 200 MiB/s beside 128 MiB live in 256 MiB, got its 200 MiB/s,
  against 49 while the gap was the stale age.
  Over a live heap rich in pointers it got about 30, as before:
  20 times the last call is about the stale age there.
- After a cache was dropped whole, `TryReserve` admitted a request that needed the room 30 to 33 s later,
  and `Reserve` 0.2 s later.
  After a cache held for 100 s, past calls that did not help, both took 20 to 30 s.
- No enforced run of the burst that does not fit, of retained growth or of the free heap in pieces was killed,
  in 59 runs each.
  Under the rules as they stand that held again before the first release, on both kernels,
  and for the sweep's burst at `GOMEMLIMIT` 85% and the default margin
  ([measured](research/2026-12-06-kill-runs-before-the-first-release.md)).

In the design envelope, with heaps that are all live and every process asking ten times a second
([measured](research/2026-11-30-pressure-level-and-reclaim.md)):

- With room left no guard calls,
  and the guards took 1.6% to 2.0% of the CPU limit at the median 10 s with 10 processes under 300 millicores sampling every 500 ms,
  and 0.7% to 0.8% with 3 processes under one processor sampling every 100 ms.
- Short of room, over 600 s, each guard made 2 to 3 calls, none of which helped
  ([measured](research/2026-12-03-what-a-sample-allocates.md));
  under the gap that doubles to a ceiling, 2 to 4, and 0.8% and 1.9% of the limit, in one run
  ([measured](research/2026-12-04-one-gap-with-a-ceiling.md));
  they are read as the net's, since no counter tells its calls from the others.
  The guards took 2.0% to 2.4% of the limit over the run under 300 millicores, beyond the same processes without a guard,
  and 0.7% to 0.9% under one processor, against aims of 5% and 2%.
  Processes that allocate and drop at the margin, whose calls help, are not judged by these aims but by how often they call:
  see open question 19.
  With a call every 30 s, the rule before, they took 4.9% to 5.5% and 1.6% to 1.8%
  ([measured](research/2026-12-01-net-backoff-and-reclaim-gap.md)).
- The costliest 10 s is not the guards':
  the runtime's forced collection, every 2 minutes in all the processes at once,
  took 15% to 16% of the limit under 300 millicores with no guard.
  With guards the costliest 10 s was within 13 ms of that,
  and 114 to 139 ms above it under one processor, 1.1 to 1.4 points.
- A cache dropped whole was admitted by `TryReserve` 30 to 45 s later,
  and after 100 s over a heap all live 5 to 33 s later, twice about 115 s
  (measured, [before](research/2026-12-01-net-backoff-and-reclaim-gap.md) a sample allocated less
  and [after](research/2026-12-03-what-a-sample-allocates.md), alike);
  the rule allows 2 minutes, and 3 with `GOGC` off, which was not run.
  After 240 s over a heap all live, when the net had called twice and backed off to 2 minutes,
  it was admitted 3 to 119 s later in 12 runs, 120.1 to 120.3 s after the last collection:
  the runtime's own collection found the cache and one call of the guard, by its estimate of the garbage (read), returned it;
  the net found none ([measured](research/2026-12-04-what-is-seen-after-a-drop.md)).
  A waiting `Reserve` returned 0.2 s later, twice in 12 runs 25 to 30 s later.

For `Reserve` the calls had brought the widest gap between two admissions from about two minutes to about one second
([measured](research/2026-11-27-free-os-memory.md);
on cgroup v2, on 6.8, [as well](research/2026-11-27-guard-on-target-kernels.md)).
Before the gap doubled after a call that helped it was 0.6 to 0.7 s on both kernels,
and 26 s while the buffers are held so that no call can help
([measured](research/2026-11-29-calls-to-return-memory.md)).
Under the rule above a process held at the margin went up to 28.5 s without an admission,
and a waiter that follows others waited 30.1 s
([measured](research/2026-12-04-one-gap-with-a-ceiling.md));
in the runs before v1.0.0 one process of ten went 36.9 s
([measured](research/2026-12-07-runs-owed-before-v1.md)).

oomori only reads `GOMEMLIMIT`.
The caller sets it through `memlimit`.
Two processes in one cgroup that each take a share of the same total can oversubscribe it,
which the [user guide](guide.md#several-processes-in-one-container) points out.

## Platforms

| Platform | Total | Available | Verified by |
|---|---|---|---|
| Linux | as above | as above | unit tests on fixture trees; real kernels |
| Windows | `ullTotalPhys` from `GlobalMemoryStatusEx` in `kernel32.dll`, standard library only (read) | `ullAvailPhys` from the same call (read) | fixture tests of the decoding; the tests run on Windows at every change, with the reader against `Win32_ComputerSystem` and `Win32_OperatingSystem` |
| macOS | sysctl `hw.memsize`, standard library only (measured) | the free, file-backed and purgeable pages times the page size: sysctl `vm.page_free_count`, `vm.page_pageable_external_count`, `vm.page_purgeable_count` and `vm.pagesize` (measured) | fixture tests of the decoding; the tests run on macOS at every change, with the reader against `sysctl` and `vm_stat` |
| other | `errors.ErrUnsupported` | `errors.ErrUnsupported` | cross-compilation |

On platforms other than these three,
`TotalMemory` and `AvailableMemory` return `errors.ErrUnsupported` without reading the variable.

On Windows and macOS the guard has a host layer and a Go runtime layer and no cgroup layer.
A caller's bound applies there too, with the host's used memory as its usage; see [Headroom](#headroom).
On other platforms the guard admits every request and says so in its statistics;
[API](#api) says exactly what each method does there.

No platform needs a module beyond the standard library,
and a module that requires oomori gains no indirect requirement
([measured](research/2026-12-05-macos-memory-from-sysctl.md)).
On macOS no name was found by which the kernel gives the count of inactive pages,
and the standard library does not wrap the Mach call that returns one,
so the available amount there is not the free and inactive pages that other tools report.
It counts the file-backed pages that are in use and leaves out the inactive anonymous ones,
and was about a tenth of the total above theirs on the two machines measured.
Every value is read with `syscall.Sysctl` and decoded whatever its width:
`syscall.SysctlUint32` fails on the count of purgeable pages (measured), which is therefore wider than 32 bits.

Each of the two platforms is split in two parts for testing:

| Part | Content | Test |
|---|---|---|
| read | the few lines that call the system, behind a build tag | cross-compilation and `go vet`; on macOS it is also run, against `sysctl` and `vm_stat` |
| decode and compute | turning the returned struct into total and available, no build tag | unit tests on fixtures, run on Linux, including struct size and field offsets |

The guard reaches the host layer through one reader interface,
so the guard logic of both platforms is tested on Linux with a fake reader.

The read parts of Windows and macOS run with the tests of every change,
each on one version of its system: Windows on amd64 only, macOS on arm64 only.
On Linux the unit tests run with every change on amd64 and on arm64; the guests of the kernel tests are amd64.

## API

The Godoc of the package is the reference of the names; the behaviour of each call is below.

```go
func New(opts ...Option) (*Guard, error)
func Unlimited() *Guard

// Guard is a struct, so that a method added later breaks no caller.
type Guard struct{ /* unexported */ }

func (g *Guard) Available() int64
func (g *Guard) CanAllocate(bytes int64) bool
func (g *Guard) TryReserve(bytes int64) (Reservation, error)
func (g *Guard) Reserve(ctx context.Context, bytes int64) (Reservation, error)
func (g *Guard) Level() Level
func (g *Guard) Reclaim(ctx context.Context) (Reclaimed, error)
func (g *Guard) Stats() MemoryStats
func (g *Guard) Close() error

// Reservation is a value, so that TryReserve allocates nothing.
// Its zero value is valid and releases nothing.
type Reservation struct{ /* unexported */ }

func (r *Reservation) Release()

type Level int32 // LevelNormal, LevelLow, LevelCritical

type Reclaimed struct {
    Available  int64         // when the call returned
    Collected  bool          // a collection that began after the call has ended, and a sample after it is published
    RetryAfter time.Duration // how long before a call can collect again
}

var (
    ErrInsufficientMemory error // the request does not fit
    ErrInvalidSize        error // a negative size
    ErrStale              error // no successful sample for too long, and the policy rejects
    ErrClosed             error // the guard was closed
)
```

| Call | Behaviour |
|---|---|
| `New` | Fails on an invalid option, on a bound it does not accept, from either option or from the environment, on a failed resolution or first sample, and on `memory.use_hierarchy` of 0. It takes no context and waits for its first sample. Invalid: an interval of 0 or less, a margin that is not at least 0 and below 1, a negative threshold, a stale age below 1 interval, a bound of 0 or above 2^60. |
| `Unlimited` | Returns a guard in the mode of a platform without support, on every platform, without reading an option or the environment: for a caller that runs on when `New` fails, and for tests. It cannot fail. |
| `Available` | Returns the available amount, in every state; it can be negative. |
| `CanAllocate(n)` | The checks of `TryReserve` in the same order, without reserving: false where it would return an error. It changes nothing and is not counted as a rejection. |
| `TryReserve(n)` | Checked in this order. `n < 0`: `ErrInvalidSize`. Closed: `ErrClosed`. Stale: `ErrStale` under the default policy, or a zero `Reservation` and no error under the policy that admits. `n = 0`: a zero `Reservation` and no error. Does not fit: `ErrInsufficientMemory`, counted as one rejection. Otherwise a live reservation. |
| `Reserve(ctx, n)` | The same checks, with one more after the size, closed and `ErrStale`, and before any admission: a context that is already done returns its error. The threshold is above 0 and `n` reaches it: wait for a fresh sample, then check the state again. When the request does not fit it joins the line described under [Reservations](#reservations), and is decided by a published sample, by a change to stale or closed, or by its context. It returns when admitted, when `ctx` is done, with the context's error, or with the error of the state. A nil error always comes with a reservation that is live, or zero where the table says so. Waking and trying again is not a rejection. A call that ends with the context's error after it waited for room counts as one; a call that only waited for its fresh sample, or whose context was done on arrival, counts as none. A later `Reserve` does not pass an earlier one that waits; `TryReserve` is not held back by the line. Unless `WithoutFreeOSMemory` is given, a line whose first waiter has waited through two published samples makes the guard return free memory to the system, as the [Go runtime layer](#go-runtime-layer) says. |
| `Release` | Hands the amount to the sampler; see [Reservations](#reservations). A second call on the same variable does nothing. It works in every state, after `Close` too. |
| `Level` | One atomic load, in every state; see [Pressure level](#pressure-level). |
| `Reclaim(ctx)` | Checked in this order. Closed: `ErrClosed`. Stale: `ErrStale`, under either policy. A context that is already done: its error. Unsupported, or no call to make: the available amount, without a collection. Otherwise as [Reclaiming after shedding](#reclaiming-after-shedding) says. |
| `Stats` | Works in every state. Reports, per level, the limit, usage and working set; which term is tightest; whether a cgroup level is visible; the state, the time of the last success, the last error and the failures in a row; what is held, as the budget minus the available amount and never below 0; what is pending; the number of rejections; and the calls to return memory the guard made, with how many of them helped. Its values are read one after another and can be an instant apart. |
| `Close` | Sets the state to closed, wakes every waiter with `ErrClosed`, stops the sampler and the watchdog and waits for them; it takes no context, so a sample whose read never returns holds it. A second call does nothing; concurrent calls are safe. |

`New(opts...)` takes the sampling interval, the safety margin, the stale age and its policy,
the threshold for a large reservation, the caller's bound, the low threshold and the hysteresis of the level,
`WithoutFreeOSMemory`, which stops the guard from returning free memory to the system on its own,
and `WithMaxFreeGap`, the ceiling of the gap between such calls.
Tests reach the files, the mount IDs, the clock and the host through unexported seams, not through options.

On a platform without support `New` validates its options and the environment as everywhere, then succeeds and starts no sampler.
The size check, `Close` and a done context behave as in the table.
Past those, `Available` returns the largest `int64`, `CanAllocate` returns true,
`TryReserve` and `Reserve` return a zero `Reservation` and no error, and the statistics say the platform is unsupported.
`TotalMemory` and `AvailableMemory` return `errors.ErrUnsupported`.

## Open questions

No question below waits for a plan: each says what settled it, a measurement or a choice of the owner,
and what it leaves unmeasured.
Each keeps its number, because other documents cite it.
A question that opens is added here and names the plan that settles it;
a recommendation is not a decision.

1. **A signal for an invisible ancestor on cgroup v2.**
   A container sees its own level only, and that level has `memory.pressure`.
   Its totals rise when a parent's limit causes the reclaim and stay at zero otherwise
   ([measured](research/2026-11-25-memory-pressure-under-parent-limit.md) on 6.8).
   The signal was small, 30 ms of stall, the averages did not move, and the memory reclaimed was page cache.
   Settled: not used.
   When anonymous memory without swap grew towards a parent's limit, it read 0 until the kill
   ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md) on 6.8);
   a limit supplied by the caller is the remedy.
2. **What double counting costs.**
   Between the first write and the sample after the release the amount is in usage and in `held`.
   The rule is fixed: the whole of `held` is subtracted, and nothing leaves it before a sample that began after the release.
   Settled: the rule stays.
   With the objects since the last collection counted as spare, a steady load paced well under its limit was admitted in full with no false rejection,
   so the false rejections plan 004 measured came from the garbage, not from `held`
   ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md)).
   That rule was dropped by [plan 006](plans/006-spare-memory-under-retained-growth.md),
   and with the free heap counted, where it is, the load gets a quarter of its throughput again.
   A load flat out is held to about its budget in each interval.
3. **The stale age.**
   Settled: 10 intervals, by the owner's choice;
   a stale guard rejects by default, by the owner's decision, and the other policy admits.
   In an hour of load no sample failed at 100 ms or 250 ms, on the development machine and on both target kernels,
   and the widest gap between two successful samples was 291 ms
   ([measured](research/2026-11-27-guard-on-target-kernels.md)).
4. **Whether checking the mounts once is enough.**
   The rule: `/proc/self/cgroup` on every sample,
   and the levels resolved again only on the triggers listed under [Sampling and states](#sampling-and-states).
   Plan 003 observed the cgroup mounts of a running process for an hour in each environment measured, and saw no change
   ([measured](research/2026-11-28-mount-observer.md));
   it found the renamed cgroup on cgroup v1 read through the kept descriptors
   ([measured](research/2026-11-28-cgroup-replaced-under-path.md)), which a check of membership now closes.
   The options of the cgroup2 superblock are left out of the second read of `mountinfo`.
   Settled: the rule stays, by the owner's decision of 2026-12-05.
   A limit lowered while the process ran, and a move to another cgroup, were each followed within about one interval
   ([measured](research/2026-11-28-oom-kill-rates.md) on 5.4 and 6.8).
5. **The cost of reading `memory.stat`.**
   On a large hierarchy the read can make the kernel aggregate statistics.
   Whether the file can stay open and be re-read with `pread` was the question.
   On 5.4 and 6.8 a kept descriptor of the limit file, the usage file and `memory.stat` does return the current value
   ([measured](research/2026-11-26-mount-id-and-kept-descriptors.md)).
   Settled: left as a limit, by the owner's choice of 2026-12-03.
   The owner reopened it on 2026-12-06, and plan 023 built the kept files, the tag `exp/2026-12-06-kept-files`:
   a sample made 27 system calls where it makes 45,
   and the processor time of a whole guard at 100 ms on 6.8 was not lower by more than two runs of one build differ
   ([measured](research/2026-12-06-cgroup-files-kept-open.md)).
   Not adopted, by the condition the plan set before the runs.
   What a read costs on a level with a large number of descendants was not measured;
   the design envelope is one container in a pod.
6. **Reclaimable garbage counted as used.**
   Reopened by [plan 006](plans/006-spare-memory-under-retained-growth.md).
   The owner chose to count the free heap and, under `GOMEMLIMIT`, the objects since the last collection as room:
   counted as used, they made the guard reject 60% to 90% of a fitting burst without need;
   counted as room, at most 21%, at the cost of a burst that does not fit admitted about 18% more slowly
   and 2 kills in 100 bursts on 5.4
   ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md)).
   The objects since the last collection can still be reachable, and a growing heap was killed under that rule,
   so the guard counts the free heap alone, and only where the Go runtime layer binds first,
   since a free heap in pieces does not hold a large allocation.
   Settled: the rule stays, by the owner's choice of 2026-12-03;
   plans 007 to 013 were measured under it.
7. **Fairness among callers blocked in `Reserve`.**
   Settled: they wait in one line, by the owner's choice; see [Reservations](#reservations).
8. **The safety margin's base.**
   Settled: a fraction of `total`, 20% by default, kept by the owner.
   `total` does not hold `GOMEMLIMIT`, so the margin comes on top of the room a `GOMEMLIMIT` ratio already keeps:
   with `GOMEMLIMIT` at 90% of the cgroup limit, the default margin stops admission near 70% of that limit.
   The README's example of `GOMEMLIMIT` is 85%: with the objects since the last collection counted as spare,
   85% with the default margin passed both gates of plan 004's sweep on both kernels
   ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md));
   with the free heap counted only, it fails the gate on false rejections
   ([plan 006](plans/006-spare-memory-under-retained-growth.md)).
   Under the present rule for the calls to return memory, 14% to 18% of a fitting burst is rejected without need at that pair;
   a margin of 10% keeps it at or under 5% on both kernels, by 1 to 2 points, with no kill of the sweep's burst in 59 runs
   ([measured](research/2026-11-29-calls-to-return-memory.md)).
   The owner kept 20% and 85% on 2026-11-30:
   retained growth and a free heap in pieces were measured for kills only at 20%, and a larger margin gives the earlier signal.
   A pressure level has been measured since ([report](research/2026-11-30-pressure-level-and-reclaim.md)), at a margin of 20% only,
   and the owner kept the pair on 2026-12-01.
9. **The threshold for a large reservation.**
   Settled: off by default; plan 004 measured nothing that calls for it.
10. **Resolution rules not measured on a real kernel.**
    The resolver was run against real mounts on 5.4 and 6.8, and each rule it was run against held
    ([report](research/2026-11-26-resolver-under-real-mounts.md)).
    Three rules were not reached there:
    the second read of `mountinfo` when a mount is placed during the walk,
    the pinning of a mount by an open directory, and the failure on a mount ID that cannot be read.
    Settled: with the resolver held between its steps, each held on 5.4 and 6.8
    ([report](research/2026-11-28-resolver-held-between-steps.md)).
11. **Memory released before it was written.**
    Settled: the whole unwritten amount is over-admitted where the cgroup is the tighter term,
    and nothing where `GOMEMLIMIT` is, since the runtime counts what it mapped
    ([measured](research/2026-11-28-sweep-steady-and-spare-memory.md)).
12. **Which process sheds first.**
    Processes in one cgroup read the same room, so with one fixed threshold all of them reach the level low together,
    a small one as soon as a large one.
    Settled: one fixed threshold, by the owner's choice of 2026-12-01; see [Pressure level](#pressure-level).
    The rule that puts the largest process at low first was measured and is not built in
    ([measured](research/2026-11-30-pressure-level-and-reclaim.md)).
13. **Whether a drop of small objects is seen.**
    Settled: it is not, when the objects are dropped among live ones;
    see [Reclaiming after shedding](#reclaiming-after-shedding)
    ([measured](research/2026-11-30-pressure-level-and-reclaim.md)).
    The largest queue of the first consumer is of this kind: objects of about 64 bytes, linked by pointers.
    A queue dropped from its oldest end is seen in full where it was allocated alone,
    and not at all where an object that stays live was allocated after each of its own:
    what was allocated between its objects decides it, not the end that is dropped
    ([measured](research/2026-12-04-what-is-seen-after-a-drop.md)).
    Which of the two a program's queue is nearer to was not measured for any program,
    nor a queue with fewer live objects between.
14. **`memory.high` as a ceiling for the level low.**
    `memory.high` is not a limit, by the owner's decision, and the budget does not count it.
    Above it the kernel reclaims from the cgroup and slows its tasks down (read),
    which is the load the level exists to give warning of.
    Settled: not built, by the owner's choice of 2026-12-03, until a consumer sets `memory.high`.
    No run of [plan 009](plans/009-pressure-level-and-reclaim.md) set `memory.high`, and nothing it measured calls for it.
15. **The level and the free heap counted as room.**
    Settled: the level stays read from the budget, and what it can skip is in the documentation,
    by the owner's choice of 2026-12-05 ([measured](research/2026-12-05-remedies-for-a-level-that-skips-low.md),
    after [the report of plan 015](research/2026-12-04-level-that-skips-low.md)).
    The free heap counts as room only where the Go runtime layer binds first.
    When the usage of other processes makes the cgroup bind, the whole of it leaves the budget in one sample,
    and the level can go from normal to critical with nothing in between.
    Measured with 3 processes sampling every 100 ms and 10 sampling every 500 ms.
    A process that held a free heap larger than its budget under `WithoutFreeOSMemory` skipped low in 20 of 20 runs,
    on both target kernels; with the guard's own calls the free heap was returned before the cgroup bound.
    With a free heap 20 MiB under the budget, on 6.8, the holder skipped low in 5 runs of 10 under `WithoutFreeOSMemory`.
    With the guard's calls the same sample is read, and the level is back at normal one call later, 11 to 12 ms.
    With 80 MiB under the budget the holder did not skip.
    Apart from the free heap, a level skips low when the usage crosses the band of low between two samples.
    With each process sampling at its own place in the interval, on 6.8:
    no process of 780 skipped where the band was twice the growth in an interval;
    5 of 1 040 did where it was once the growth, with every sample on time;
    and half the processes did at half the growth.
    A band widened by `WithLowLevel` behaved as the default band does at the same ratio, measured at a ratio of one.
    So the advice is to do at critical what is done at low, and to keep the band at twice the growth in an interval or more.
    A variant that reads the level without the free heap, the tag `exp/2026-12-05-level-read`,
    removed the skip beside a free heap and is not adopted: its level does not follow the budget.
    Its holder read low while 583 MiB were available to it, for 37 to 38 s until the net's call,
    and for the whole run under `WithoutFreeOSMemory`.
    A level that was low stayed low after the memory was dropped, until the free heap was returned,
    and under `WithoutFreeOSMemory` the level read critical for 400 to 500 ms with 582 MiB available.
    Under the steady growth [plan 009](plans/009-pressure-level-and-reclaim.md) measured, the level never skipped low.
    Not measured: a widened band of twice the growth, and how often the sample before the guard's call reads critical.
    5.4 has one run of each cell, which went the same way.
16. **A `GOMEMLIMIT` that follows the room of the container.**
    Settled: not adopted, by the owner's choice ([measured](research/2026-12-02-memory-limit-that-follows-the-container.md)).
    A limit set at each sample to the process's own usage plus the room of the cgroup, with a floor above the live heap
    and a breaker on the collector's processor time, did not lower the kills of the first consumer's burst.
    Beside a process that holds a large live heap it left the guard a budget of the room less two margins:
    under 300 millicores both processes were refused for most of the run,
    and under one processor the scope took 63% to 72% more processor time.
    A call to `debug.SetMemoryLimit` itself took under 1 µs.
17. **The calls for the net, and the gap before a reclaim.**
    Settled: the net backs off to 2 minutes while the room stays short,
    and `Reclaim` is held for 20 times a call only by a call made for a `Reclaim`, by the owner's choice;
    see [Go runtime layer](#go-runtime-layer) and [Reclaiming after shedding](#reclaiming-after-shedding)
    ([measured](research/2026-12-01-net-backoff-and-reclaim-gap.md)).
18. **What a sample allocates.**
    Settled ([measured](research/2026-12-03-what-a-sample-allocates.md)):
    a sample reads each file into a buffer that is used again and parses the bytes.
    One sample of three levels then allocated about 2 KiB in 45 allocations, where it allocated 25 KiB in 98
    (measured on a workstation, by a benchmark); most of what was left was the opening of the files.
    Read by the bare descriptor and not through an `os.File`,
    with the baseline of the levels and the channel that wakes waiting callers made only when they are needed,
    it allocates about 0.5 KiB in 17 allocations and makes 45 system calls, where it made 63
    ([measured](research/2026-12-06-sample-system-calls-and-guard-layout.md) on a workstation);
    12 of the 17 are the names of the files, which the open copies.
    The look at a level taken for the real root adds one allocation of 16 bytes, where the process sees that level.
    At an interval of 100 ms the earlier figure was a hundredth of 1 GiB in about 42 s,
    and a guard with less available than that garbage called `debug.FreeOSMemory` to return it:
    9 to 13 times in 600 s in the normal case, against 2 to 3 now.
    By arithmetic, between two forced collections of the runtime,
    what is left reaches a hundredth of the total only where the total is under about 230 MiB.
    That garbage is also what had ended the pause of open question 20 sooner than the net.
    With next to nothing available, what a program drops without a call to `Reclaim` is now found by the net
    or by the runtime's forced collection, and no sooner by a collection for the guard's own garbage.
19. **Calls that help and do not grow rarer.**
    While the gap between the guard's calls to return memory grew only when they did not help,
    processes held at the margin, whose calls help every time, called at the least gap for as long as they were held:
    3 such processes in 1 GiB under one processor, each with a live heap of 160 MiB of nodes,
    called once in 1.4 to 1.9 s each,
    and their guards cost 12.8% to 17.3% of the CPU limit where the aim is 2%;
    10 processes under 300 millicores cost 21.9% to 29.7% where the aim is 5%
    ([measured](research/2026-12-04-calls-that-help-under-stress.md)).
    Settled: the gap doubles after each call of the guard's own, helped or not,
    up to a ceiling of 30 s that `WithMaxFreeGap` can lower, by the owner's choice of 2026-12-04;
    the rule is under [Go runtime layer](#go-runtime-layer).
    At the margin the guard is judged by how often it calls and not by the aims for its cost
    ([specification](spec.md)).
    Measured in a variant ([plan 017](plans/017-gap-that-doubles-while-the-room-stays-short.md),
    [report](research/2026-12-04-gap-that-doubles.md))
    and confirmed as built on 6.8 ([plan 019](plans/019-one-gap-with-a-ceiling.md),
    [report](research/2026-12-04-one-gap-with-a-ceiling.md)):
    - A process held at the margin calls once in 30 s once its gap has grown:
      11 to 14 times in 300 s with 3 processes and 10 to 20 with 10, where it called once in 1.4 to 1.9 s.
      No process was killed.
      In the runs before v1.0.0 the gap of one process of ten did not grow to the ceiling, in three runs of four:
      it made 25 to 40 calls in 300 s
      ([report](research/2026-12-07-runs-owed-before-v1.md)).
    - Against the same processes without a guard the guards still cost 4.4% of the limit with 3 processes
      and 16.4% to 16.7% with 10;
      more than half of that is the probe's callers,
      which ask again 10 ms after a refusal and are refused for nearly all of a run.
      Net of that loop, read against a control that waits as a refused caller does,
      they cost 2.0% with 3 processes and 3.0% to 3.9% with 10;
      in the variant the mean of a kernel was 1.4% to 2.0% and 3.3% to 3.6%,
      where the rule before cost 11.8% to 15.6% and 14.3% to 20.4% by the same reading.
      A ceiling of 60 s cost no less than 30 s.
    - A waiter that follows others, and a cache dropped with no call to `Reclaim` while the gap is at its ceiling,
      waited up to 30 s.
      The first request that waits on another waited 1.3 to 2.9 s, and 1.7 to 3.3 s after a time with room.
    - In the variant only, and not run again as built:
      at the margin a process was admitted 7% to 28% of what the rule before admitted;
      a second burst that begins within the gap waited up to 30 s for its first call;
      `Reclaim` after a shed and the free heap returned before the container fills were as before.
    - Under a ceiling of 5 s one process whose requests wait on one another was served 41 where it was served 14,
      for twice the processor time, in one run.
      What a lower ceiling costs several processes held at the margin is not measured.

    Seen in the runs of the variant, and not measured apart:
    after a quiet time, a call of the net that did not help is followed by 30 s without a call,
    though the process is at the margin again;
    and a waiter granted while a call still runs allocates during it, so the call can be judged not to have helped.
    Read from the rule as built, and not run:
    since a call that helps no longer returns the gap, the calls after those 30 s stay 30 s apart
    for as long as memory stays short, where the variant's gap grew again from 20 times a call.
20. **What is admitted when the room opens.**
    Two processes whose requests in flight come to 2.5 times the margin, and that do not call `Reclaim`,
    fill the cgroup with their first requests, are refused everything until a guard's call returns their buffers,
    and are then let through together:
    when a call ended a pause, 3 to 14 requests, 79 to 323 MiB, were admitted within 200 ms.
    39 of 40 runs of 180 s were killed, 22 of them within 2 s of the end of a pause
    ([measured](research/2026-12-03-large-requests-from-several-processes.md), with pauses of 6 to 33 s).
    A pause now lasts as long as the net waits, 30 to 41 s in 19 of 21, and ends the same way, with as many kills
    ([measured](research/2026-12-03-what-a-sample-allocates.md)).
    A call to `Reclaim` after a refusal does the same more often.
    Reservations bound it within one process and not across processes.
    Settled: not built, by the owner's choice of 2026-12-03.
    Admitting only a part of newly opened room at first would need no coordination;
    it was not tried: the bound on what a process has in flight covers the case without it,
    and the kill rate is the last of the priorities.

Plans 004 and 006 changed the rule for the Go runtime layer, and the verification of plan 003 was run again after each
([measured](research/2026-11-28-guard-with-spare-memory.md), [again](research/2026-11-29-guard-with-bound-spare.md) on 5.4 and 6.8).

## Decisions made in review

The owner asked for an outside review of these documents and left the judgment of its findings to the author.
These choices were made there; each is the owner's to overturn.

| Decision | Alternative |
|---|---|
| A caller releases once the memory was written: straight after a buffer is filled, or when its work is done; the guard keeps the amount held until a sample has seen it. The owner has seen this and named the filled buffer as the usual case. | Release straight after allocating, which leaves unwritten memory in no account. |
| `New` returns an error; a `Reservation` is a value type; four named errors of a request, and since 2026-12-06 `ErrInvalidConfig` for a setting that is not valid, by the owner's choice. The owner made `Guard` a struct as well on 2026-12-05. | The interface types of the first sketch. |
| A bad value of the bound is an error. | Ignoring it. |
| From v1.0.0 the documented meaning of the API is kept until a new major version; a minor release can add to it, and can change a default or what the guard does on its own, which the changelog then names. The [user guide](guide.md#compatibility) has the list. | Promising the defaults and the guard's own rules as well, which freezes numbers that a measurement can still move. |
| The safety margin is a fraction of `total`. | A fraction of the limit of the level with the least headroom. |
| cgroup v1 with `memory.use_hierarchy` of 0 is refused. | Computing from the leaf alone. |
| A level is visible only when the kernel reports its directory on the expected mount. | Inferring visibility from the order of `mountinfo`. |
| With no visible cgroup level, `New` succeeds on the host terms alone and says so in the statistics. | Returning an error. |
| A running guard that, when its levels are resolved again, has lost one or was moved to a cgroup it cannot read, fails its samples, goes stale and rejects. | Carrying on with the levels that are left. |
| A reading above 2^60 bytes is an error. | Clamping it. |
| Without options: 100 ms, 20% margin, stale after 10 intervals, no threshold. | The other end of the owner's starting ranges. |
| A `Reservation` has one owner; concurrent release of one variable is a caller's error. | An atomic flag inside it, which costs a `go vet` exception. |
| Calls to `Reserve` that wait are served strictly in the order they arrived, and a later one joins the line even when it would fit. | Serving whichever waiter fits, which lets small ones pass a large one again. |
| A waiter larger than the whole budget is passed over and keeps its place. | Holding the line behind it until its context ends. |
| `TryReserve` is not held back by the line. | Refusing it while anyone waits, which changes when a request that fits is admitted. |
