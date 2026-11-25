# oomori design

This document describes how oomori meets [spec.md](spec.md), as currently designed.
It is kept current: when an experiment or the implementation settles something, the text here changes.

No code exists yet, so most of this is a design to be tested.
Each claim about the kernel or about another library carries one of three labels:

- **measured** — run on a real kernel; the report is cited from [research/](research/).
- **read** — taken from source code or documentation, not executed.
- **unverified** — an expectation that nothing has checked yet.

## Architecture

```
background sampler (every 100–250 ms)
  ├─ cgroup levels: limit, usage, inactive file pages
  ├─ host: MemAvailable from /proc/meminfo
  └─ Go runtime: runtime/metrics
        ↓ computes the budget, stores it in an atomic snapshot
query path (no file read, no system call, no allocation)
  CanAllocate(n): budget − reserved ≥ n
  TryReserve(n) : same test, then adds n to reserved with compare-and-swap
```

The sampler is the only code that reads `/proc` and the cgroup files.

## Three quantities

The design uses three different amounts of memory, and they must not share a name.

| Name | Definition | Where it lives |
|---|---|---|
| raw available | the least headroom over every visible cgroup level and the host | computed by the sampler; returned by `AvailableMemory` |
| budget | the lesser of raw available and the Go runtime headroom, minus the safety margin | stored in the snapshot |
| available | budget minus reserved | computed on the query path; returned by `Guard.Available` |

`reserved` is a separate atomic counter, not part of the snapshot.
A reservation adds to it and a release subtracts from it, so it is subtracted exactly once, at query time.

The safety margin is taken here as a fraction of the limit of the tightest level, 15–20% to start.
That base is itself an [open question](#open-questions).

## Headroom

For every cgroup level `i` the process can see, from the leaf upwards:

```
workingSet_i = usage_i − inactiveFile_i
headroom_i   = limit_i − workingSet_i      (the level is skipped when it has no limit)
```

The host adds `headroom_host = MemAvailable`.

```
rawAvailable = min(headroom of every visible level, headroom_host)
```

The Go runtime adds `headroom_go = GOMEMLIMIT − (total − released)`, skipped when no limit is set.
How this layer should be judged is an [open question](#open-questions).

```
budget = min(rawAvailable, headroom_go) − safetyMargin
```

## What is visible depends on the deployment

| Deployment | Visible levels | Ancestor limits | Ancestor usage | Evidence |
|---|---|---|---|---|
| process or systemd service on the host | every level | read per level | read per level | cgroup v2: [measured](research/2026-11-25-cgroup-v2-host-observations.md) on 6.17, host only; cgroup v1: every level was read from the node on 5.4 in the [pod](research/2026-11-25-k8s-1.23-pod-visibility.md) and [Docker](research/2026-11-25-docker-podman-visibility.md) measurements |
| cgroup v1 container or pod, privileged or not | its own level only | `hierarchical_memory_limit` gives the least limit of the whole hierarchy | not visible | [measured](research/2026-11-25-k8s-1.23-pod-visibility.md) on 5.4 in a Kubernetes v1.23 pod with containerd and the systemd cgroup driver; [earlier](research/2026-11-24-cgroup-v1-container-visibility.md) on 5.4 and 6.1 with mounts set up by hand |
| cgroup v2 container or pod in its own cgroup namespace | its own level only | not visible | not visible | [measured](research/2026-11-25-k8s-1.31-pod-visibility.md) on 6.8 in a Kubernetes v1.31 pod, and [under Docker and Podman](research/2026-11-25-docker-podman-visibility.md) |
| cgroup v2 container in the cgroup namespace of the host | every level | read per level | read per level | the same two measurements: a privileged pod under containerd, and `--cgroupns=host` under Docker and Podman |

Inside a container with a single visible level the formula reduces to:

```
limit        = v1: min(memory.limit_in_bytes, hierarchical_memory_limit)
               v2: memory.max
headroom     = limit − workingSet of the visible level
rawAvailable = min(headroom, MemAvailable)
```

One rule finds the directory in every measured case:
take the path from `/proc/self/cgroup` relative to the root field of the mount, then join it to the mount point.

| Measured case | Path in `/proc/self/cgroup` | Root field of the mount | Result |
|---|---|---|---|
| own cgroup namespace, cgroup v1 or v2 | `/` | `/` | the mount point |
| namespace of the host, cgroup v2 | the path as the node sees it | `/` | that path under the mount point |
| namespace of the host, cgroup v1 | the path as the node sees it | that same path | the mount point |

Joining the path to the mount point without the first step gives a directory that does not exist in the third case.

Which namespace a container gets is the engine's choice and cannot be inferred:
under containerd a privileged cgroup v2 pod shares the namespace of the node,
while a privileged Docker or Podman container keeps its own.
For a container in its own namespace the cgroup driver changes the path on the node and nothing the container can see.

Measured with a kubelet on containerd, with Docker under both cgroup drivers,
and on cgroup v2 with Podman as root under both managers and rootless
([report](research/2026-11-25-docker-podman-visibility.md)).
Rootless Docker and a kubelet on Docker are unverified;
[plans/001-real-kernel-harness.md](plans/001-real-kernel-harness.md) covers them.
Podman on cgroup v1 is unverified and will stay so: the owner decided not to measure it.

## Known blind spots

These follow from the visibility table and go into the user documentation.

- When the limit comes from an ancestor, the usage of everything else under that ancestor is not visible.
  On Kubernetes that ancestor is `kubepods.slice`, or the pod.
  The process's own usage is only a lower bound of the ancestor's usage, so the headroom is optimistic.
  Only the safety margin covers this.
- The usage of other pods on the node shows up only in the host-wide `MemAvailable`.
- On cgroup v2 an ancestor's limit is not visible from inside a container that has its own cgroup namespace
  ([measured](research/2026-11-25-k8s-1.31-pod-visibility.md) on 6.8).
  `memory.stat` has no counterpart of `hierarchical_memory_limit`,
  and no other file in the cgroup directory reports an ancestor's limit.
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
- cgroup v1 with `memory.use_hierarchy` set to 0 is not handled.
  oomori assumes it is 1, which is what systemd sets at boot on the target.

## cgroup files

| | cgroup v2 | cgroup v1 |
|---|---|---|
| path | the `0::` line of `/proc/self/cgroup`, plus mountinfo | the line of the `memory` controller, plus mountinfo |
| mount point | the last mountinfo entry for the mount point ([measured](research/2026-11-25-automemlimit-real-kernels.md) on 6.8: a covered mount was resolved by the releases that handle it) | the last mountinfo entry for the mount point (measured) |
| limit | `memory.max`; `max` means no limit | the lesser of `memory.limit_in_bytes` and `hierarchical_memory_limit`; `9223372036854771712` means no limit (measured) |
| usage | `memory.current` | `memory.usage_in_bytes` |
| page cache | `inactive_file` in `memory.stat` | `total_inactive_file` in `memory.stat` |
| kill count | `oom_kill` in `memory.events` | `memory.oom_control` (unverified across kernel versions) |
| root cgroup | the real root has no `memory.max` or `memory.current` (measured on 6.17 and 6.8); the root of a cgroup namespace has them, and `/proc/self/cgroup` reads `0::/` there (measured on 6.8) | the files exist but describe the whole machine (unverified) |
| ancestor limits apply | always | only when `memory.use_hierarchy` of the root is 1 (measured on 5.4) |

The rule for a missing limit file is: read it when it exists, treat the level as unlimited when it does not.

The cgroup v1 "no limit" value is the top of the `int64` range rounded down to the page size.

When a later mount covers an earlier one at the same mount point, the later one is what the process sees.
`automemlimit` v0.7.4 fails on a covered mount on both cgroup versions and v0.7.5 on cgroup v1;
v1.0.2 resolves it on both ([measured](research/2026-11-25-automemlimit-real-kernels.md) on 5.4 and 6.8).

systemd writes `MemoryMax=` to `memory.max` and `MemoryHigh=` to `memory.high`.
A service's limit is on the leaf and a slice's limit is on an ancestor, so walking up on the host covers both.

## Large allocations

A request above a size threshold may re-read the cgroup status synchronously before it is answered.
That is a slow path, taken on purpose, and the only place where a query reads files.
The threshold is not chosen yet; it is one of the starting parameters in [spec.md](spec.md).

## Total and available memory

```go
// Names are not final. Neither function needs a Guard.
func TotalMemory() (uint64, error)     // the most the process can use
func AvailableMemory() (uint64, error) // how much is left now
```

Both share the path resolution and the limit reading of the sampler; there is one implementation.
Both read files on every call and are not meant for a hot path.
The hot path uses a `Guard`.

### TotalMemory

```
TotalMemory = min(MemTotal, limit of every visible level, v1 hierarchical_memory_limit)
```

- It always returns a concrete number.
  With no cgroup, with an unlimited cgroup, or with a limit above the memory of the machine, it returns `MemTotal`.
  It returns an error only when a read or a parse fails.
- Its signature is that of `memlimit.Provider`, so it plugs in without oomori importing `memlimit`:

  ```go
  // Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
  memlimit.Set(
      memlimit.WithProvider(oomori.TotalMemory),
      memlimit.WithRatio(0.8),
  )
  ```

- `memory.high` is not counted for now; see the [open questions](#open-questions).
- It has the blind spots listed above.

What it adds over `automemlimit` v1.0.2
([comparison](research/2026-11-25-automemlimit-real-kernels.md) on both target kernels):
it returns the memory of the machine when there is no limit, where `FromCgroup` returns an error,
and it caps a limit above the memory of the machine.
v1.0.2 was right in every scenario where the limit can be read, so the function adds no reading it gets wrong.
`memlimit` has a fallback of its own for the first point, which the comparison did not exercise.
Whether v1.0.2 alone would be enough is settled by
[plans/002-cgroup-resolution-and-totals.md](plans/002-cgroup-resolution-and-totals.md).
The function costs little either way, because the sampler needs the same path resolution to read usage.

### AvailableMemory

It returns the raw available amount defined above: no safety margin, no reservations, no Go runtime layer.

Both functions return `uint64` while `Guard.Available` returns `int64`.
That is deliberate.
The guard's value can be negative after the margin and the reservations are subtracted,
and how far below zero it is carries information.
The two functions return raw readings, which cannot be negative.

The implementation oomori replaces computed "free" as the Go runtime limit minus the cgroup working set.
`AvailableMemory` has a different meaning, so a consumer that migrates must not treat the two as equal.

### A limit supplied by the caller

On cgroup v2 a container in its own cgroup namespace finds no report of an ancestor's limit,
under Kubernetes, Docker or Podman alike.
A container whose own limit is the tightest one does not need this.
It is the optional safe path for a container without a limit, or under a parent with a lower one.

The caller can give oomori an upper bound in two forms, and may use both:

- an option when a guard is created;
- an environment variable, which also reaches `TotalMemory` and `AvailableMemory`, since they take no arguments.

Every bound is an upper bound, so oomori takes the least of what it reads, the environment variable and the option.
A bound never raises a limit that was read.
The formulas above for the total and for the available amount gain the bound as one more term.
For the available amount the bound acts as one more level, whose usage is that of the process's own level.

The bound corrects the total and nothing else.
The room left stays optimistic: what the bound describes is shared with other containers,
and their usage is still not visible.
Only the safety margin covers that.

A guard given the bound only as an option computes a lower number than `AvailableMemory`, which cannot see the option.
The environment variable keeps the two equal.

In Kubernetes the pod can pass `limits.memory` through the downward API.
For a container without a limit the kubelet then gives the allocatable memory of the node,
which is below the limit of `kubepods.slice`
([measured](research/2026-11-25-k8s-reserved-memory.md)).

Not settled, and left to the plans that implement it:
the names of the option and of the variable, the format of the value,
and what happens when the variable holds something that is not a number.

## Go runtime layer

The sampler reads the Go runtime through `runtime/metrics`:
`/gc/gomemlimit:bytes`, `/gc/heap/goal:bytes`, `/gc/heap/live:bytes`, `/memory/classes/total:bytes`,
`/memory/classes/heap/released:bytes` and `/memory/classes/heap/free:bytes`.
The memory counted against the limit is total minus released, as `runtime/debug.SetMemoryLimit` documents (read).

`go:linkname` is not used ([study of go-rtml](research/2026-11-24-go-rtml.md)).
If sampling turns out to lag too far behind a burst, the remedies are a shorter interval
or a synchronous `metrics.Read` for a large allocation.

oomori only reads `GOMEMLIMIT`.
The caller sets it through `memlimit`.
Two processes in one cgroup that each take a share of the same total can oversubscribe it,
which the user documentation must point out.

## Platforms

| Platform | Total | Available | Verified by |
|---|---|---|---|
| Linux | as above | as above | unit tests on fixture trees; real kernels |
| Windows | `ullTotalPhys` from `GlobalMemoryStatusEx` in `kernel32.dll`, standard library only (read) | `ullAvailPhys` from the same call (read) | cross-compilation, `go vet`, fixture tests of the decoding |
| macOS | `Total` from gopsutil's `mem.VirtualMemory`, which reads sysctl `hw.memsize` (read) | `Available` from the same call: free plus inactive pages from `host_statistics` (read) | cross-compilation, `go vet`, tests with a fake reader |
| other | `errors.ErrUnsupported` | `errors.ErrUnsupported` | cross-compilation |

On Windows and macOS the guard has a host layer and a Go runtime layer and no cgroup layer.
On other platforms the guard admits every request and says so in its statistics.

gopsutil is imported only in files built for macOS.
A Linux or Windows binary does not contain it, and a Linux build downloads no module for it;
`go.mod` and `go.sum` list it on every platform
([measured](research/2026-11-25-gopsutil-darwin-only.md)).
Windows does not use gopsutil because its memory package pulls in `wmi` and `go-ole` there.

Each of the two platforms is split in two parts for testing:

| Part | Content | Test |
|---|---|---|
| read | the few lines that call the system, behind a build tag | cross-compilation and `go vet` only |
| decode and compute | turning the returned struct into total and available, no build tag | unit tests on fixtures, run on Linux, including struct size and field offsets |

The guard reaches the host layer through one reader interface,
so the guard logic of both platforms is tested on Linux with a fake reader.

Known risk: the read part is never executed.
On Windows it is hand-written,
so a wrong procedure name, struct size or calling convention passes compilation and every test,
and shows only when someone runs it on a real machine.
On macOS the read part is gopsutil's own code, which its users run;
what is left in this repository is a few lines that pass two fields on.

## API sketch

Names and signatures are not final.

```go
type Guard interface {
    Available() int64
    CanAllocate(bytes int64) bool
    TryReserve(bytes int64) (Reservation, error)
    Reserve(ctx context.Context, bytes int64) (Reservation, error)
    Stats() MemoryStats
    Close() error // stops the sampler
}

type Reservation interface {
    Release()
}
```

- `New(opts...)` takes the sampling interval, the safety margin, the root of the cgroup file system
  (injectable for tests), the policy for a stale snapshot and an upper bound on memory supplied by the caller.
- `MemoryStats` reports the limit, usage and working set of every level, which level is tightest,
  the time of the sample, the reserved amount and the number of rejections.

## Open questions

Each one names the plan whose experiments settle it.
A recommendation is not a decision.

1. **A signal for an invisible ancestor on cgroup v2.**
   A container sees its own level only, and that level has `memory.pressure`.
   Its totals rise when a parent's limit causes the reclaim and stay at zero otherwise
   ([measured](research/2026-11-25-memory-pressure-under-parent-limit.md) on 6.8).
   The signal was small, 30 ms of stall, the averages did not move, and the memory reclaimed was page cache.
   Whether it rises early enough to act on when anonymous memory grows towards the limit is not measured.
   Until then it is a candidate, not a substitute for a limit supplied by the caller.
   Settled by [plans/004-oom-experiments-and-defaults.md](plans/004-oom-experiments-and-defaults.md).
2. **Double counting.**
   Reserved memory that has since been allocated appears both in the sampled usage and in `reserved`.
   Recommendation: subtract the whole of `reserved`, accept the double count and measure the false rejection rate;
   only if it is too high, subtract only what was reserved since the last sample.
   Settled by [plans/004-oom-experiments-and-defaults.md](plans/004-oom-experiments-and-defaults.md).
3. **`memory.high`.**
   Exceeding it throttles and reclaims but does not kill.
   Whether it counts as a limit is undecided;
   it is raised with the owner in [plans/002-cgroup-resolution-and-totals.md](plans/002-cgroup-resolution-and-totals.md).
4. **A stale snapshot or a failed read.**
   When the sampler is stuck for several intervals, the guard can reject, admit or re-read synchronously.
   Recommendation: re-read once; if that fails, keep the last snapshot and mark it in the statistics.
   Settled by plan 003.
5. **A limit that changes while the process runs.**
   A changed systemd property, or the process moved to another cgroup.
   How often the path is resolved again is settled by plan 004.
6. **The cost of reading `memory.stat`.**
   On a large hierarchy the read can make the kernel aggregate statistics.
   Whether the file can stay open and be re-read with `pread` is measured in
   [plans/003-sampler-and-guard.md](plans/003-sampler-and-guard.md).
7. **Swap.**
   Recommendation: do not count swap as available.
   Confirmed with the owner in plan 002.
8. **Reclaimable garbage counted as used.**
   The headroom formulas count garbage not yet collected, and free spans the runtime keeps, as used.
   The expectation, not yet measured, is that with a large live heap `headroom_go` approaches zero before every collection,
   so the guard would reject periodically with no real pressure.
   The same applies to the working set of the cgroup.
   Candidates, settled by plan 004:
   - judge the Go layer in three steps as go-rtml does, and treat it as full only when a collection cannot bring it down;
   - subtract the runtime's free heap, or an estimate of what is reclaimable, from the cgroup usage;
   - judge the two layers separately: the Go layer answers whether collection still works,
     the cgroup layer answers how far the cgroup is from a kill.
9. **Waking a blocked `Reserve`.**
   Who wakes a waiting caller, a release or a new sample, and in what order.
   Settled by plan 003.
10. **The safety margin's base.**
    This document takes it as a fraction of the tightest limit; the experiments in plan 004 may show a better base.
11. **The threshold for a large allocation.**
    Above which size a request re-reads the cgroup status, and what that costs.
    Implemented in plan 003, chosen in plan 004.
