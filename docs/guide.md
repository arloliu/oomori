# oomori user guide

This guide is for a program that uses oomori: what to call, what to set and what to expect.
[spec.md](spec.md) states what oomori must do, and [design.md](design.md) how it does it, with every measurement.
The numbers here were measured on the two target kernels;
the design cites the report of each, and a few are linked from here to their report under [research/](research/).

- [How the guard counts](#how-the-guard-counts)
- [Create and close a guard](#create-and-close-a-guard)
- [Which call to use](#which-call-to-use)
- [The pressure level](#the-pressure-level)
- [Reclaim after shedding](#reclaim-after-shedding)
- [GOMEMLIMIT and the safety margin](#gomemlimit-and-the-safety-margin)
- [The collections the guard makes](#the-collections-the-guard-makes)
- [Containers and Kubernetes](#containers-and-kubernetes)
- [Several processes in one container](#several-processes-in-one-container)
- [When the guard cannot sample](#when-the-guard-cannot-sample)
- [Options](#options)
- [Statistics](#statistics)
- [What it costs](#what-it-costs)
- [Platforms](#platforms)
- [What the guard cannot see](#what-the-guard-cannot-see)

## How the guard counts

A background goroutine takes a sample every interval, 100 ms by default.
A sample reads the cgroup levels the process can see, the memory of the machine and the Go runtime.
Every query answers from the last sample.

The guard keeps three amounts apart:

| Amount | What it is | Where to read it |
|---|---|---|
| total | the least limit over the cgroup levels, the machine and the caller's bound | `Stats().Total`, `TotalMemory()` |
| budget | the least room over those terms and `GOMEMLIMIT`, minus the safety margin | `Stats().Budget` |
| available | the budget minus what is reserved | `Available()`, `Stats().Available` |

Where one cgroup limit decides, the total divides like this:

```
total
├── used                  the working set: usage without the page cache that can be dropped
├── available             what CanAllocate and TryReserve answer from
├── held                  reserved, and not yet given back by a sample
└── safety margin         20% of the total by default, never admitted
```

- **The room of a level** is its limit minus its working set.
  The level with the least room decides, which need not be the cgroup of the process itself.
- **`GOMEMLIMIT`** is one more term of the budget.
  It is not in the total.
- **The budget and the available amount can be negative**,
  once the margin and what is held are subtracted.
- **Not counted:** `memory.high`, which is not a limit, and swap, which is not available memory.

`TotalMemory` and `AvailableMemory` use the same readings without a guard.
They subtract no margin, do not look at the Go runtime, and read files on every call.

## Create and close a guard

```go
g, err := oomori.New()
if err != nil {
    return err
}
defer g.Close()
```

- **One guard for a process.**
  Each guard keeps its own account, so two guards can admit against the same room.
  Create it in `main`, pass it to the code that asks, and close it at the end.
  oomori keeps no default guard.
- **`New` takes one sample before it returns**, so no query runs before a first reading.
- **`New` fails** on an invalid option, on a bound that is not a size, and when the first sample fails.
  cgroup v1 with `memory.use_hierarchy` of 0 is such a failure: oomori refuses it.
  The first two match `ErrInvalidConfig` with `errors.Is`, and a failed sample never does.
- **`New` and `Close` take no context.**
  A read of a kernel file cannot be interrupted;
  a caller who needs a deadline calls `New` in a goroutine of its own.

A program that must start when `New` fails falls back to a guard that admits everything.
It still stops on `ErrInvalidConfig`:
a mistyped `OOMORI_MEMORY_LIMIT` would otherwise turn the guard off with one line in a log.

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

`Unlimited` reads nothing, runs no sampler and reports `StateUnsupported`.
Use it in tests as well.

### Test what your program does on a refusal

`Guard` is a struct, not an interface, so that oomori can add a method without breaking a program.
A test that needs a guard that refuses, or one that reads low, declares an interface of the calls the program makes.
A `*oomori.Guard` satisfies it, and so does a type of the test:

```go
// The calls this program makes.
type memoryGuard interface {
    CanAllocate(bytes int64) bool
    Level() oomori.Level
}

// In a test: a guard that refuses everything and reads critical.
type fullGuard struct{}

func (fullGuard) CanAllocate(int64) bool { return false }
func (fullGuard) Level() oomori.Level    { return oomori.LevelCritical }
```

## Which call to use

| Call | Takes the room | Waits | Use it for |
|---|---|---|---|
| `CanAllocate(n)` | no | never | a hint on the hot path |
| `Available()` | no | never | a number to compare or to log |
| `TryReserve(n)` | yes | never | a large allocation, or callers that ask at the same time |
| `Reserve(ctx, n)` | yes | until `ctx` is done | work that may wait for room |
| `Level()` | no | never | shedding before a refusal |

The first three and `Level` load atomic values and nothing else.
Sizes are `int64`, as in `runtime/debug`.

### Ask without reserving

```go
if !g.CanAllocate(int64(len(msg))) {
    return ErrBusy
}
```

`CanAllocate` holds nothing.
Callers that ask at the same instant all pass against the same number,
so use it where each request is small beside the margin.

### Reserve and release

```go
r, err := g.TryReserve(size)
if err != nil {
    return err
}

buf := make([]byte, size)
fill(buf)

r.Release()
```

**Release once the memory has been written.**
The kernel charges a page when it is first written.
A reservation released before that leaves the memory in no account: not held, and not yet in the usage.

| The caller | Releases |
|---|---|
| allocates a buffer and fills it | straight after the fill |
| cannot tell when its memory was written | when the work that needed it is done |
| gives the allocation up | at once |

A released amount comes back on the next sample that began after the release.
So the bytes admitted within one interval cannot exceed the budget, even when the memory is freed at once.

A `Reservation` is a value with one owner.
Its zero value is valid and releases nothing, and a second `Release` on the same variable does nothing.
Releasing two copies, or one variable from two goroutines at once, is the caller's error.

### Wait for room

```go
r, err := g.Reserve(ctx, size)
```

`Reserve` waits until the request fits or `ctx` is done.
Waiting calls stand in one line, in the order they came, and `TryReserve` is not held back by the line.
With `WithLargeThreshold`, a `Reserve` of that size or more first waits for a fresh sample.

### The errors of a request

| Error | Meaning | What to do |
|---|---|---|
| `ErrInsufficientMemory` | the request does not fit | refuse the work, or shed |
| `ErrStale` | no sample has succeeded for the stale age | see [When the guard cannot sample](#when-the-guard-cannot-sample) |
| `ErrClosed` | the guard was closed | stop asking |
| `ErrInvalidSize` | a negative size | fix the caller |

`ErrInvalidConfig` is not an error of a request.
`New`, `TotalMemory` and `AvailableMemory` return it for an option or a value of `OOMORI_MEMORY_LIMIT` that is not valid.
On a platform without a reader the two functions return `errors.ErrUnsupported` and do not check the variable.

## The pressure level

`Level` says how close the budget is to nothing, at the cost of a query.

| Level | With the defaults | Leaves it when |
|---|---|---|
| `LevelNormal` | the budget is at least 10% of the total | |
| `LevelLow` | the budget is under 10% of the total | the budget is back at 12% or more |
| `LevelCritical` | the budget is 0 or less | the budget is above 2% |

`WithLowLevel` sets the 10% and `WithLevelHysteresis` the 2%.

**Shed when the level leaves normal.**
Where the usage grows steadily and nothing is reserved,
the level turns low before the first refusal, by about a tenth of the total divided by the rate of growth:

| Growth in 1 GiB | Low comes before the first refusal by |
|---|---|
| 10 MiB a second | 10 s |
| 50 MiB a second | 2 s |
| 200 MiB a second | 0.5 s |

**Do at critical what you do at low, and more.**
The level is read at each sample, so it can go from normal to critical with no low between:

- when the usage grows by more than the band of low between two samples.
  No process skipped low where the band was twice the growth in an interval,
  and 1 in 200 did where it was once that growth.
  Widen the band with `WithLowLevel` where the usage can grow by more than 5% of the total in an interval.
- when the process holds a free heap nearly as large as its budget and other processes fill the container.
  The guard then returns the free heap, and the level is back at normal with the next sample;
  under `WithoutFreeOSMemory` it stays critical.

**The level follows the budget, not the available amount.**
Reservations that are held do not move it, so a caller that reserves reads `Available` as well.

**The level is not a health check.**
A sample that fails, a stale guard and a closed guard keep the level they had.
Read `Stats().State` to tell a guard that cannot sample from a healthy one.

**Nothing is pushed.**
The guard has no callback and no channel.
A program that holds memory it could shed while it makes no query reads the level in a loop of its own.

## Reclaim after shedding

Memory a program dropped still counts as used until the Go runtime collects it.
So a program that has shed goes on reading no room, although the room is there.

`Reclaim` asks the guard for a collection that returns memory to the system,
waits for a sample taken after it, and reports the available amount then.

```go
if g.Level() != oomori.LevelNormal {
    queue.DropOldest(batch)

    r, err := g.Reclaim(ctx)
    switch {
    case err != nil:
        return err
    case !r.Collected:
        retryAfter(r.RetryAfter) // too soon after the last collection
    }
}
```

| Field | Meaning |
|---|---|
| `Available` | the available amount when the call returned |
| `Collected` | true when a collection that began after the call has ended and a sample after it was published |
| `RetryAfter` | how long to wait before a call can collect again |

- **Drop first, call after.**
  An object dropped after the collection began can survive it.
- **Call it for a batch, not for every dropped item.**
  It is a full collection of the process.
  Over a live heap of 128 MiB rich in pointers it held the caller about 50 ms on one processor
  and 100 to 200 ms under a CPU limit of 300 millicores;
  with 512 MiB live before the drop, 54 to 130 ms and 308 to 499 ms
  ([report](research/2026-12-04-what-is-seen-after-a-drop.md)).
- **Callers that arrive before the collection begins share it.**
  A caller that arrives while one runs, or too soon after the last one, returns at once with `Collected` false.
  The guard then makes one collection of its own for that caller, at a later sample.
- **It is not a way to try a refused request again.**
  Where several goroutines or several processes ask for large amounts at once, all of them see the room it makes.
  Two processes in 256 MiB with 4 goroutines each asking for 16 to 32 MiB, calling `Reclaim` after a refusal,
  were killed in every run when they asked with `CanAllocate` alone, and in about half the runs with `TryReserve`.
- **It collects under `WithoutFreeOSMemory` too.**
  That option stops only the collections the guard makes by itself.

**Small objects dropped among live ones give nothing back.**
Their pages stay in use, so `Reclaim` reports no more room than before,
although the runtime reuses the freed slots for objects of the same size.
Which end of a queue is dropped does not change that; what was allocated between its objects does:
a queue of 64-byte objects was reported in full where it had been allocated alone,
and not at all where an object that stays live had been allocated after each of its own.

## GOMEMLIMIT and the safety margin

oomori only reads `GOMEMLIMIT`.
Set it with [automemlimit](https://github.com/KimMachineGun/automemlimit), from the total oomori computes:

```go
// Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
memlimit.Set(
    memlimit.WithProvider(oomori.TotalMemory),
    memlimit.WithRatio(0.85),
)
```

**The margin comes on top of `GOMEMLIMIT`.**
The margin is a part of the total, and `GOMEMLIMIT` is not in the total.
With `GOMEMLIMIT` at 85% of the cgroup limit and the default margin of 20%,
admission stops once the Go runtime uses about 65% of that limit.

| `GOMEMLIMIT` | Margin | A burst that fits, rejected without need |
|---|---|---|
| 85% | 20%, the default | 14% to 18% |
| 85% | 10% | 3% to 4% |

Those figures are for one process in its cgroup ([report](research/2026-11-29-calls-to-return-memory.md)).
At the default pair no measured burst was killed on either target kernel.
A program whose `GOMEMLIMIT` already keeps room may lower the margin with `WithSafetyMargin`.
A larger margin gives the earlier signal.

**The free heap counts as room** where `GOMEMLIMIT` leaves less room than the cgroup:
the runtime reuses it or returns it before it passes the limit.

## The collections the guard makes

The guard can stop admitting before the heap grows enough for the runtime to collect.
Dropped buffers would then fill the budget for good.
So the guard calls `debug.FreeOSMemory` itself, on a goroutine of its own, in three cases:

1. the room left is less than the garbage it estimates the Go heap to hold;
2. the room is less than the whole heap, and the runtime has not collected for 30 seconds;
3. the first `Reserve` in line has waited two samples.

Each call is a full collection, so the guard spaces them:

- It waits at least 20 times as long as the last call took.
- The wait doubles after each call the guard makes on its own while memory stays short, up to 30 seconds.
  It returns once memory has not been short for as long as the wait is.
- The 30 seconds bound the doubling, not the first rule:
  after a collection that took more than 1.5 seconds, 20 times its length is the wait, and that is longer.
- While the room stays less than the whole heap, the 30 seconds of the second case double too, up to 2 minutes.

What follows for a program:

| Situation | What to expect |
|---|---|
| a process held at the margin of its memory | it is admitted about what one call in 30 seconds returns: shed, and call `Reclaim` |
| a `Reserve` that waits there | it is held by the same wait; a request that never fits waits until its context is done |
| a large cache dropped, and nothing allocated after | the room shows in 30 to 45 seconds; up to 2 minutes after a long time all live, 3 with `GOGC` off |
| the same, with a call to `Reclaim` after the drop | the room shows in under a second |

`Reclaim` is not held by the wait of the guard's own calls.

| Option | Effect |
|---|---|
| `WithMaxFreeGap(d)` | lowers the 30 seconds, for more processor time; the 20 times stay |
| `WithoutFreeOSMemory()` | stops the three cases; `Reclaim` still collects |

With `WithoutFreeOSMemory`,
a process that holds more free memory in its heap than its budget reads a normal level until the container fills,
and a critical one in the next sample.

`Stats().FreeCalls` counts the calls,
and `Stats().FreeCallsHelped` those that lowered what the Go runtime holds by a hundredth of the total or more.

## Containers and Kubernetes

oomori works however the process was started:
on a host, as a systemd service, in a Docker or Podman container, or in a Kubernetes pod.
It reads what the cgroup mount of the process shows, and assumes no layout of the hierarchy.

What it reads was run in these environments,
and the [design](design.md#what-is-visible-depends-on-the-deployment) has the reports:

- a host and a systemd service;
- a Kubernetes pod with containerd: v1.23 on Linux 5.4 with cgroup v1, and v1.31 on Linux 6.8 with cgroup v2;
- Docker, under both cgroup drivers;
- Podman on cgroup v2, as root and rootless.

It was not run under rootless Docker, under a kubelet on Docker, or under Podman on cgroup v1.
Nothing is known to differ there, and nothing was measured.

What a process can see decides what oomori can read:

| Where the process runs | Levels it sees | A limit above its own cgroup |
|---|---|---|
| on the host, or as a systemd service | every level | read |
| a cgroup v1 container or pod | its own | read: the kernel reports the least limit of the hierarchy |
| a cgroup v2 container or pod, in a cgroup namespace of its own | its own | **not visible** |

### A limit the process cannot see

On cgroup v2 a container without a memory limit of its own cannot read a limit set above it.
In Kubernetes that is the limit the node keeps for all pods:
the total is then too high by what the node reserves.
A container whose own limit is the lowest one is not affected.

For that case, supply an upper bound in the environment variable `OOMORI_MEMORY_LIMIT`.
The downward API can fill it in:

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

- The bound never raises a limit that was read: the least applies.
- Unset or empty means no bound.
- Anything else that is not a size from 1 to 2^60 bytes, a fraction such as `1.5Gi` included, is an error.
  It is never ignored.
- The variable is read once by `New`, and on every call by `TotalMemory` and `AvailableMemory`.
  A change on the node reaches the process only when it is restarted.

`WithMemoryLimit` and `WithMemoryLimitString` give a guard a bound in code.
The two functions do not see a bound given that way.
An empty string given to `WithMemoryLimitString` is an error: an option that was passed never means no bound.

**The bound is for a container.**
The room under a bound is the bound less a usage, and that usage is not the memory of the process alone:

- where the process's own cgroup gives a reading, the working set of that cgroup: everything charged to it;
- where its own does not, the working set of the lowest level above it that gives one;
- where no level gives one, as on Windows and macOS, the used memory of the whole machine.

In a container the first is the program and little else.
In a login session, or in a service that shares its cgroup, a bound under what that cgroup already uses has no room under it.
The guard can then admit only into free heap that the Go runtime holds under a `GOMEMLIMIT`,
and with none the level reads critical and every request above 0 is refused.

**The bound corrects the total, and nothing else.**
The usage of the other cgroups under a level the process cannot see stays invisible,
so the available amount can be optimistic even with a bound.
Only the safety margin covers that.

## Several processes in one container

Separate processes in one cgroup, such as a server and its plugins, each keep their own account.
Only the readings of the cgroup tie them together:
what one admits reaches the others once it is written and sampled.
Until then they can admit against the same room, and **the safety margin is what covers the gap**.

### Size the margin

The margin has to cover the sum, over the other processes, of:

- what each can admit within one interval, or within the stale age when a sampler falls behind;
- what each holds in reservations, or released before writing.

A path that calls only `CanAllocate` holds nothing, so its peak within an interval counts in full.

### When the number of processes is known: a share for each

Give each process its own share of the limit as `GOMEMLIMIT`, through `memlimit` with a ratio for each process.
A share bounds a process by itself, since the Go runtime term of a guard counts only its own process.

- Leave part of the limit out of the shares for memory the Go runtime does not count, such as cgo.
- Lower the margin with `WithSafetyMargin`: it is a part of the limit, not of the share.
- Processes that each take a share of the same total can oversubscribe it:
  the shares together have to stay under the limit.
- A busy process cannot borrow the share of an idle one.

Two processes with 40% each and a margin of 5% were never killed in the measurements.
The shares matter most to processes that only ask with `CanAllocate`:
two of them with `GOMEMLIMIT` at 90% of the limit each were killed in about a quarter of the runs.

### When it is not: bound what is in flight

A share has to be set before a process starts.
Where the number of processes is not fixed:

- reserve the large allocations with `TryReserve`;
- bound, in each process, how much it can admit within one interval of the guard:
  the sizes of all the requests it starts in that time, added up.
  Where each request lasts about an interval, that is what the process has in flight at once.
  Requests that are written and dropped faster add up to more,
  since what is dropped counts as used until the runtime collects it.

A reservation bounds one process, not the sum:
two processes that reserve each admit up to their own budget against the same room.
So what the other processes can admit within one interval has to stay under the margin.
With N processes, each keeps to the margin divided by N − 1.

| Requests in flight in the other processes | Result |
|---|---|
| 0.63 of the margin, 2 processes | refused, and never killed, over an hour at the margin |
| the same rule, 3 processes and 10 | not killed in 20 runs of 3 minutes of each |
| 2.5 times the margin, 2 processes | 19 of 20 runs of 3 minutes were killed |

**No setting of the guard covers requests in flight above the margin.**

### Sample less often

Each process runs its own sampler, so the cost of sampling grows with the number of processes.
With many processes under a small CPU limit, `WithInterval(500 * time.Millisecond)` keeps the cost small;
the stale age grows with it to 5 s.
[What it costs](#what-it-costs) has the figures.

## When the guard cannot sample

| State | Entered when | A request |
|---|---|---|
| `StateHealthy` | the last sample succeeded | is answered from the available amount |
| `StateDegraded` | the last sample failed, and the last success is recent | is answered from an amount that only falls |
| `StateStale` | no sample has succeeded for the stale age | is rejected with `ErrStale`, or admitted under `StaleAdmit` |
| `StateClosed` | `Close` was called | is rejected with `ErrClosed` |
| `StateUnsupported` | the platform has no reader, or the guard is `Unlimited` | is admitted |

The stale age is 10 intervals by default, and `WithStaleAge` sets it.

**Choose the stale policy by what a rejection does.**
Under the default, `StaleReject`, a pipeline that drops what the guard rejects drops everything while the guard is stale.
Such a pipeline may prefer `WithStalePolicy(oomori.StaleAdmit)`,
which admits every request without accounting until a sample succeeds.

A guard goes stale when its reads keep failing, or when its cgroup can no longer be read:
a process moved to a cgroup that no mount shows, for one.
`Stats().LastError` says why the last sample failed.

`Reclaim` returns `ErrStale` on a stale guard under either policy: there is no sample to report the room from.

## Options

| Option | Default | Accepts | Change it when |
|---|---|---|---|
| `WithInterval(d)` | 100 ms | above 0 | many processes share a small CPU limit: 500 ms |
| `WithSafetyMargin(f)` | 0.2 | 0 ≤ f < 1 | `GOMEMLIMIT` already keeps room, or processes have shares |
| `WithLowLevel(f)` | 0.1 | 0 ≤ f < 1; 0 leaves two levels | the usage can grow by more than 5% of the total in an interval |
| `WithLevelHysteresis(f)` | 0.02 | 0 ≤ f < 1 | the level flaps around its threshold |
| `WithMemoryLimit(n)` | none | 1 to 2^60 bytes | a limit is not visible and the environment cannot carry it |
| `WithMemoryLimitString(s)` | none | a size such as `512Mi` | the same, from a configuration value |
| `WithStaleAge(d)` | 10 intervals | at least one interval | samples are expected to stall for longer |
| `WithStalePolicy(p)` | `StaleReject` | `StaleReject`, `StaleAdmit` | a rejection drops data |
| `WithMaxFreeGap(d)` | 30 s | above 0, at most 30 s | a process at the margin should be admitted more, for more processor time |
| `WithoutFreeOSMemory()` | off | | the guard must never collect unasked |
| `WithLargeThreshold(n)` | 0, off | 0 or more bytes | a `Reserve` of that size should be judged on a fresh sample |

A fraction is rounded to the nearest part per million, and one that rounds to 1 is refused, as 1 is.

The fractions are parts of the total and are rounded to the nearest part per million.

## Statistics

`Stats` works in every state.
Its values are read one after another and can be an instant apart.

| Field | Meaning |
|---|---|
| `State` | the state of the guard |
| `Level` | the pressure level of the last published sample |
| `LastSuccess` | when the last successful sample began |
| `LastError` | why the last sample failed; nil after a success |
| `Failures` | the samples in a row that failed |
| `CgroupVisible` | whether the last successful sample saw any cgroup level |
| `Cgroups` | for each visible cgroup level: its path, limit, usage and working set, the process's own first |
| `Tightest` | the term with the least room: a cgroup path, or `TightestHost`, `TightestBound` or `TightestGoRuntime` |
| `Total` | the most the process can use |
| `Budget` | the least room minus the margin; can be negative |
| `Available` | the budget minus what is held; can be negative |
| `Held` | what is reserved and not yet given back |
| `Pending` | what was released and not yet given back by a sample |
| `Rejections` | requests rejected for lack of room, and calls to `Reserve` that gave up after waiting for it |
| `FreeCalls`, `FreeCallsHelped` | the collections the guard made, and those that returned a hundredth of the total or more |

Worth a metric or an alert:

- `State` other than healthy, with `LastError`.
- `Level`, and how long it stays away from normal.
- `Rejections`, as a rate.
- `Tightest`: `TightestGoRuntime` means `GOMEMLIMIT` binds first, and a cgroup path that the cgroup does.
- `CgroupVisible` false in a container: the guard is running on the memory of the machine alone.

## What it costs

A query is one or two atomic loads.
A sample reads a few small files; one sample of three levels allocates about 0.5 KiB.

Measured on the two target kernels, as a share of the CPU limit of the container;
the first two rows are from the [report on the sampler under a CPU quota](research/2026-11-29-sampler-under-cpu-quota.md),
and the design has the others:

| Case | The guards took |
|---|---|
| 10 processes under 300 millicores, sampling every 100 ms | 7% to 9% of the quota |
| the same, sampling every 500 ms | under 2% |
| the same at 500 ms, short of room with every heap all live, over 10 minutes | 2.0% to 2.4%, beyond the same processes without a guard |
| 3 processes held at the margin, allocating and dropping, on one processor | about 2%, net of the callers' own retries |
| 10 such processes under 300 millicores | 3% to 4%, net of the same |

- **Short of room over a live heap**, each guard asks for a collection after 30 s,
  and then at a wait that doubles to 2 minutes.
- **Held at the margin**, where nearly every collection helps,
  each guard collects once in 30 seconds once its wait has grown.
  With 10 processes in one container the wait of one of them did not grow, in three runs of four:
  it collected 25 to 40 times in 5 minutes, where the others collected 10 to 12 times.
- **A caller that asks again 10 ms after each refusal spends more than the guards do.**
  Shed on a refusal; do not spin on it.

## Compatibility

oomori follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
**Before v1.0.0 a minor release can break any of what follows**,
and the [changelog](../CHANGELOG.md) says where it does.
From v1.0.0:

- **Kept until a new major version:**
  - the exported names and their signatures;
  - what the reference says a function, a method, an option, a constant or a field of the statistics means;
  - that the named errors match with `errors.Is`;
  - the name of `OOMORI_MEMORY_LIMIT`, and a value that is accepted stays accepted with the same meaning;
  - the three levels and the states there are, by value and by the name `String` returns;
  - the three values of `Tightest` that are not a path.
- **Can be added in a minor release:**
  a function, a method, an option, an error, a field of `MemoryStats`, `CgroupStats` or `Reclaimed`, and a state.
  So write those structs with the names of their fields, and give a `switch` over a `State` a default.
- **Can change in a minor release, and the changelog names it:**
  a default, and what the guard does on its own between your calls:
  when it samples, when it returns memory to the system and how long it waits between two such calls.
- **Promised in no release:**
  the text of an error, and the order and the timing in which `Stats` reads its values.
- **A fix** of behaviour that differs from this guide or from the reference can come in any release.
- **Go:** the minimum version is the `go` directive of `go.mod`, and it rises only in a minor release.
- **Kernels:** the measurements behind the numbers of this guide are made on Linux 5.4 and 6.8,
  and made again on both before a release that changes a rule of the guard.
  [Platforms](#platforms) says what else is run.

## Platforms

| Platform | Total | Available | Verified by |
|---|---|---|---|
| Linux | the machine and every visible cgroup level | the least room over them | unit tests on fixtures at every change, on amd64 and arm64; runs on kernels 5.4 and 6.8, on amd64 |
| macOS | `hw.memsize` | the free, file-backed and purgeable pages | the tests run on macOS at every change, on arm64 |
| Windows | `GlobalMemoryStatusEx` | the same call | the tests run on Windows at every change, on amd64 |
| other | `errors.ErrUnsupported` | `errors.ErrUnsupported` | cross-compilation |

- **Windows and macOS are development machines, not production targets.**
  There is no cgroup there, and a limit on the process, such as a job object or a container, is not read.
  A caller's bound is compared with the used memory of the whole machine.
- **On macOS** tools that count the free and inactive pages report less available memory,
  about a tenth of the total on the two machines measured.
- **On any other platform** `New` succeeds, starts no sampler, and the guard admits every request.

## What the guard cannot see

The guard is a hint.
These are the cases where its number is too high, and only the safety margin covers them.

- **Memory nobody asked about.**
  Allocations the guard is not asked about, other processes and kernel memory can all exceed its estimate.
- **The usage under a limit above the container.**
  When the limit comes from a level the process cannot see,
  the usage of everything else under that level is invisible too.
  In Kubernetes that is the pod and the node's limit for all pods.
- **A limit above a cgroup v2 container**, unless `OOMORI_MEMORY_LIMIT` supplies it.
- **Memory released before it was written.**
  It is in no account; see [Reserve and release](#reserve-and-release).
- **Other processes in the same cgroup**, until what they admitted is written and sampled;
  see [Several processes in one container](#several-processes-in-one-container).
- **A mount placed over the cgroup files after the guard resolved them**,
  which takes the right to mount inside the container.

The design lists each with its measurement, under [Known blind spots](design.md#known-blind-spots).
