# oomori

oomori is a Go library that tells a process how much memory it may use and how much of that is left.
It reads the memory of the machine and every cgroup level the process can see, on cgroup v1 and v2.

A runtime memory guard built on the same readings is the goal of the project and is not in the package yet.
A guard lowers the chance of an out-of-memory kill; it does not rule one out.

## Status

Two functions exist, on Linux.
Their names are not final, and the module has no release.
On any other platform both return `errors.ErrUnsupported`.

```go
total, err := oomori.TotalMemory()         // the most the process can use, in bytes
available, err := oomori.AvailableMemory() // how much is left now, in bytes
```

- `TotalMemory` is the least of the memory of the machine and the limit of every cgroup level the process can see.
  With no cgroup, with no limit, or with a limit above the memory of the machine, it is the memory of the machine.
- `AvailableMemory` is the least room over the machine and those levels.
  The level with the least room decides, which need not be the cgroup of the process itself.
  Page cache that can be dropped does not count as used.
  It is 0, not an error, when a level is at or over its limit.

Both read files on every call and are not meant for a hot path.
Both return an error when a file cannot be read or understood; a failed read is never taken as "no limit".

`TotalMemory` has the signature of a limit provider of [automemlimit](https://github.com/KimMachineGun/automemlimit):

```go
// Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
memlimit.Set(
    memlimit.WithProvider(oomori.TotalMemory),
    memlimit.WithRatio(0.8),
)
```

oomori does not set `GOMEMLIMIT` itself.

## A limit the process cannot see

A container usually sees its own cgroup and none above it.
On cgroup v2 a limit on a cgroup above it is then not in the result.
In Kubernetes that is the limit the node keeps for all pods:
a container without a memory limit of its own gets a total that is too high by what the node reserves.
A container whose own limit is the lowest one is not affected.

For that case, supply an upper bound in the environment variable `OOMORI_MEMORY_LIMIT`.
In Kubernetes the downward API can fill it in:

```yaml
env:
  - name: OOMORI_MEMORY_LIMIT
    valueFrom:
      resourceFieldRef:
        resource: limits.memory
```

The value is a whole number of bytes, optionally with a unit, without regard to case.

| Unit | Multiplies by | Example |
|---|---|---|
| none, or `B` | 1 | `536870912` |
| `Ki`, `Mi`, `Gi`, `Ti`, each also with a final `B` | a power of 1024 | `512Mi`, `512MiB` |
| `K`, `M`, `G`, `T`, each also with a final `B` | a power of 1000 | `512M`, `512MB` |

The bound never raises a limit that was read.
Unset or empty means no bound.
Anything else that is not a size from 1 to 2^60 bytes, a fraction such as `1.5Gi` included,
is an error from both functions; it is never ignored.

The bound corrects the total.
The usage of the other cgroups under a level the process cannot see stays invisible,
so the available amount can be optimistic even with a bound.

## What is not counted

- `memory.high`: it is not a limit.
- Swap: it is not available memory.
- The limit of the Go runtime, `GOMEMLIMIT`.
- cgroup v1 with `memory.use_hierarchy` set to 0 is refused with an error, not handled.

## Documentation

- [docs/spec.md](docs/spec.md): what oomori must do.
- [docs/design.md](docs/design.md): how, and the known blind spots.
- [docs/plans/](docs/plans/): the work in progress.
