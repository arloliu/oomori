# One process

The common case: one Go process in its own cgroup,
on a host, as a systemd service, in a Docker or Podman container, or in a Kubernetes pod.

## Checklist

1. Create **one guard** for the process.
2. Set `GOMEMLIMIT` from the total oomori computes.
3. In a cgroup v2 container without a limit of its own, supply `OOMORI_MEMORY_LIMIT`.
4. Shed when the level leaves normal, and call `Reclaim` once per batch.
5. Choose the stale policy by what a rejection does.
6. Export `Stats` as metrics.

## One guard

Each guard keeps its own account, so two guards in one process can admit against the same room.
oomori keeps no default guard: create it in `main` and pass it down.

## Set `GOMEMLIMIT`, then size the margin

oomori only reads `GOMEMLIMIT`.
Set it with [automemlimit](https://github.com/KimMachineGun/automemlimit), from the total oomori computes:

```go
// Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
memlimit.Set(
    memlimit.WithProvider(oomori.TotalMemory),
    memlimit.WithRatio(0.85),
)
```

**The safety margin comes on top of `GOMEMLIMIT`.**
With `GOMEMLIMIT` at 85% of the limit and the default margin of 20%,
admission stops once the Go runtime uses about 65% of the limit.

| `GOMEMLIMIT` | Margin | A burst that fits, rejected without need |
|---|---|---|
| 85% | 20%, the default | 14% to 18% |
| 85% | 10% | 3% to 4% |

At the default pair no measured burst was killed on either target kernel.
A program whose `GOMEMLIMIT` already keeps room may lower the margin with `WithSafetyMargin(0.1)`;
a larger margin gives the earlier signal.

## In a container: a limit it cannot see

| Where the process runs | A limit above its own cgroup |
|---|---|
| on the host, or as a systemd service | read |
| a cgroup v1 container or pod | read |
| a cgroup v2 container or pod | **not visible** |

On cgroup v2 a container without a memory limit of its own reads a total that is too high,
by what the node reserves.
A container whose own limit is the lowest one is not affected.
Supply the limit in `OOMORI_MEMORY_LIMIT`; in Kubernetes the downward API fills it in:

```yaml
env:
  - name: OOMORI_MEMORY_LIMIT
    valueFrom:
      resourceFieldRef:
        resource: limits.memory
```

The value is a whole number of bytes, optionally with a unit: `536870912`, `512Mi`, `512M`.
A value that is not a size makes `New` fail with `ErrInvalidConfig`; it is never ignored.
The bound is for a container:
in a login session or a shared service cgroup it is compared with the usage of the whole cgroup, not of the process.

## Shed early

- **Shed when the level leaves normal**, not when requests start to fail.
  Where the usage grows steadily,
  low comes before the first refusal by about a tenth of the total divided by the rate of growth:
  10 s at 10 MiB a second in 1 GiB, 0.5 s at 200 MiB a second.
- **Do at critical what you do at low, and more.**
  The level is read at each sample, so it can go from normal to critical with no low between.
  Widen the band with `WithLowLevel` where the usage can grow by more than 5% of the total in one interval.
- **Drop first, then call `Reclaim`**, once for a batch, never for each dropped item: it is a full collection.
  Over a live heap of 128 MiB rich in pointers it held the caller about 50 ms on one processor.
- **`Reclaim` is not a retry.**
  Do not call it after a refusal to try the same request again.

## When the guard cannot sample

A guard that has had no successful sample for the stale age, 10 intervals by default, rejects every request with `ErrStale`.
A pipeline that drops what the guard rejects would then drop everything;
it may prefer `WithStalePolicy(oomori.StaleAdmit)`, which admits without accounting until a sample succeeds.
`Stats().LastError` says why the last sample failed.

## Watch

| Field | Alert when |
|---|---|
| `State` | not healthy; log `LastError` with it |
| `Level` | away from normal for long |
| `Rejections` | its rate rises |
| `Tightest` | `TightestGoRuntime` means `GOMEMLIMIT` binds first; a cgroup path means that cgroup does |
| `CgroupVisible` | false in a container: the guard runs on the memory of the machine alone |
