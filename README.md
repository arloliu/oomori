# oomori 大盛り 🍚

<p align="center">
  <img src="website/assets/images/oomori-logo.png" alt="oomori logo: a Go gopher eating an extra-large bowl of rice while the memory gauge reads 97%" width="240">
</p>

[![Go Reference](https://pkg.go.dev/badge/github.com/arloliu/oomori.svg)](https://pkg.go.dev/github.com/arloliu/oomori)
[![ci](https://github.com/arloliu/oomori/actions/workflows/ci.yml/badge.svg)](https://github.com/arloliu/oomori/actions/workflows/ci.yml)
[![docs](https://img.shields.io/badge/docs-oomori.allurio.dev-b5442c)](https://oomori.allurio.dev/)

**大盛り** (*ōmori*) is how you order the large serving in Japan.
A Go process orders its memory that way too, and the kernel's way to say "the bowl is full" is the OOM killer.

**oomori** tells the process that the bowl is nearly full, cheaply and early,
so that it drops a cache or a queue on its own and carries on.
The name starts with **OOM** on purpose.

```go
g, err := oomori.New()
if err != nil {
    return err
}
defer g.Close()

if !g.CanAllocate(int64(len(msg))) {
    return ErrBusy // memory is short: refuse, drop or shed
}
```

> **oomori is a hint, not a defence.**
> It lowers the chance of an out-of-memory kill; it does not rule one out.

## Features

- **Queries that cost almost nothing.**
  `CanAllocate`, `Available`, `Level` and `TryReserve` work on atomic values and nothing else:
  no file read, no system call, no lock, no allocation.
  Ask once for every message.
- **An early warning.**
  `Level` reads normal, low or critical, so a program sheds before a request is refused.
- **Room back after shedding.**
  `Reclaim` collects, returns the memory to the system and reports the room that came back.
- **Reservations.**
  `TryReserve` and `Release` keep callers that ask at the same time from all passing against the same number.
- **The whole cgroup hierarchy, v1 and v2.**
  Every level the process can see is read, and the one with the least room decides.
  Page cache that can be dropped does not count as used.
- **Aware of the Go runtime.**
  The guard counts `GOMEMLIMIT` and the free heap the runtime holds,
  and returns free memory to the system by itself, at a rate that is bounded.
- **Total and available memory in one call.**
  `TotalMemory` and `AvailableMemory` need no guard,
  and `TotalMemory` plugs into [automemlimit](https://github.com/KimMachineGun/automemlimit).
- **Any container environment.**
  A host, a systemd service, Docker, Podman or Kubernetes.
  Where a limit cannot be seen from inside the container, `OOMORI_MEMORY_LIMIT` supplies it.
  The [guide](docs/guide.md#containers-and-kubernetes) names the environments it was run in, and those it was not.
- **Safe when it cannot read.**
  A failed read is never taken as "no limit", and a guard that cannot sample says so.
- **No dependencies.**
  The standard library alone, no cgo, Go 1.25 or later; only its tests use testify.

## Install

```sh
go get github.com/arloliu/oomori
```

## Usage

Create one guard for the process, share it, and close it at the end.
A background goroutine samples the memory every 100 ms; every query answers from the last sample.

### Ask before you allocate

`CanAllocate` is the cheapest call, made for the hot path.

```go
func (s *Server) Handle(msg []byte) error {
    if !s.guard.CanAllocate(int64(len(msg))) {
        return ErrBusy
    }
    s.queue.Push(msg)
    return nil
}
```

### Shed early, then reclaim

`Level` usually turns low before the first refusal, so shed by the level and not by the refusals.
What a program drops still counts as used until the runtime collects it:
`Reclaim` asks for that collection and waits for a sample taken after it.

```go
level := g.Level()
if level == oomori.LevelNormal {
    return nil
}

part := 0.1
if level == oomori.LevelCritical {
    part = 0.5 // critical can come with no low before it
}
cache.DropOldest(part)

r, err := g.Reclaim(ctx)
if err != nil {
    return err
}
log.Printf("available after shedding: %d bytes", r.Available)
```

- Call `Reclaim` after shedding a batch, not after every dropped item: it is a full collection.
- `Reclaim` is not a way to try a refused request again.
- The guard does not push the level: a program that makes no query reads it in a loop of its own.

### Reserve a large allocation

A reservation takes the size out of the available amount at once, so two callers cannot both get the same room.

```go
r, err := g.TryReserve(size)
if err != nil {
    return err // ErrInsufficientMemory, ErrStale, ErrClosed or ErrInvalidSize
}

buf := make([]byte, size)
fill(buf)

r.Release() // once the memory has been written, not before
```

`Reserve(ctx, size)` is the form that waits for room until its context is done.

### Set `GOMEMLIMIT` from the real limit

oomori does not set `GOMEMLIMIT`; automemlimit does, and `TotalMemory` is a limit provider for it.

```go
// Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
memlimit.Set(
    memlimit.WithProvider(oomori.TotalMemory),
    memlimit.WithRatio(0.85),
)
```

Both functions work without a guard.
They read files on every call, so keep them off the hot path.

```go
total, err := oomori.TotalMemory()         // the most the process can use, in bytes
available, err := oomori.AvailableMemory() // how much is left now, in bytes
```

### Kubernetes: a limit the process cannot see

A container usually sees its own cgroup and none above it.
On cgroup v2 a container without a memory limit of its own then reads a total that is too high,
by what the node reserves.
A container whose own limit is the lowest one is not affected.

Supply the limit in `OOMORI_MEMORY_LIMIT`; the downward API can fill it in:

```yaml
env:
  - name: OOMORI_MEMORY_LIMIT
    valueFrom:
      resourceFieldRef:
        resource: limits.memory
```

The value is a whole number of bytes, optionally with a unit: `536870912`, `512Mi`, `512MiB`, `512M`.
A unit with an `i` is a power of 1024 and one without is a power of 1000.
A value that is not a size is an error, never ignored.

### Run on when the guard cannot start

`New` fails where it cannot read the memory safely, such as cgroup v1 with `memory.use_hierarchy` of 0.
`Unlimited` returns a guard that admits every request and reads nothing; it also stands in for a guard in tests.
A setting that is wrong, an option or `OOMORI_MEMORY_LIMIT`, fails with `ErrInvalidConfig`: stop on that one.
For a test that needs a refusal, the [guide](docs/guide.md#test-what-your-program-does-on-a-refusal) shows a guard of your own.

```go
g, err := oomori.New()
if errors.Is(err, oomori.ErrInvalidConfig) {
    return err // a mistake to fix, not a machine that cannot be read
}
if err != nil {
    log.Printf("memory guard is off: %v", err)
    g = oomori.Unlimited()
}
defer g.Close()
```

### Tune it

```go
g, err := oomori.New(
    oomori.WithInterval(500*time.Millisecond), // sample less often
    oomori.WithSafetyMargin(0.1),              // keep back 10% of the total
    oomori.WithLowLevel(0.2),                  // turn low earlier
    oomori.WithMemoryLimitString("512Mi"),     // an upper bound, for a container
)
```

| Option | Default | What it sets |
|---|---|---|
| `WithInterval` | 100 ms | how often the guard samples |
| `WithSafetyMargin` | 0.2 | the part of the total that is never admitted |
| `WithLowLevel` | 0.1 | the budget under which the level is low, as a part of the total |
| `WithLevelHysteresis` | 0.02 | how far the budget must rise before a level is left |
| `WithMemoryLimit`, `WithMemoryLimitString` | none | an upper bound for a container, beside `OOMORI_MEMORY_LIMIT` |
| `WithStaleAge` | 10 intervals | how long without a sample before the guard is stale |
| `WithStalePolicy` | `StaleReject` | whether a stale guard rejects or admits |
| `WithMaxFreeGap` | 30 s | the most the gap between the guard's own collections grows to |
| `WithoutFreeOSMemory` | off | stops the guard from collecting on its own |
| `WithLargeThreshold` | off | the size from which `Reserve` first waits for a fresh sample |

### Watch it

```go
st := g.Stats()
log.Printf("state=%s level=%s available=%d of %d, tightest=%s, rejections=%d",
    st.State, st.Level, st.Available, st.Total, st.Tightest, st.Rejections)
```

## Platforms

| Platform | What is read | How it is verified |
|---|---|---|
| Linux | the machine and every cgroup level the process can see, v1 and v2 | the tests run at every change, on amd64 and arm64; runs on kernels 5.4 and 6.8, on amd64 |
| macOS | the machine only, through `sysctl` | the tests run on macOS at every change |
| Windows | the machine only, through `GlobalMemoryStatusEx` | the tests run on Windows at every change, on amd64 |
| other | nothing | the guard admits every request and reports `StateUnsupported` |

- On a platform of the last row `TotalMemory` and `AvailableMemory` return `errors.ErrUnsupported`.
- On macOS the available memory is the free, file-backed and purgeable pages.
  Tools that count the free and inactive pages report less,
  about a tenth of the total on the two machines measured.

## Good to know

- **One guard for a process.**
  Two guards do not see each other's reservations and can admit against the same room.
- **The margin comes on top of `GOMEMLIMIT`.**
  With `GOMEMLIMIT` at 85% of the limit and the default margin,
  admission stops once the Go runtime uses about 65% of the limit.
  A program whose `GOMEMLIMIT` already keeps room may lower the margin.
- **Several processes in one container** each keep their own account.
  Only the readings of the cgroup tie them together,
  and no setting of the guard covers requests in flight that add up to more than the margin.
  The [guide](docs/guide.md#several-processes-in-one-container) says how to size them.
- **Not counted:** `memory.high`, which is not a limit, and swap, which is not available memory.
- **A bound is compared with the usage of the whole cgroup of the process**, not of the process alone.
  It is for a container; the [guide](docs/guide.md#a-limit-the-process-cannot-see) says what it reads elsewhere.
- **The API is stable from v1.0.0.**
  The [guide](docs/guide.md#compatibility) says what a release keeps, and what a minor release can add or change.

## Documentation

| Document | What it holds |
|---|---|
| [the site](https://oomori.allurio.dev/) | getting started, and best practices for one process, several processes and a small CPU limit |
| [docs/guide.md](docs/guide.md) | how to use oomori: every call, every option, sizing and what to expect |
| [CHANGELOG.md](CHANGELOG.md) | what each release added and changed |
| [pkg.go.dev](https://pkg.go.dev/github.com/arloliu/oomori) | the reference of the API |
| [docs/spec.md](docs/spec.md) | what oomori must do, and the decisions behind it |
| [docs/design.md](docs/design.md) | how it works, what was measured and the known blind spots |
| [docs/research/](docs/research/) | the report of each measurement |

## License

[Apache License 2.0](LICENSE)

The Go gopher was designed by [Renée French](https://reneefrench.blogspot.com/)
and is licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
