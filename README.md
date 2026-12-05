# oomori

oomori is a Go library that tells a process how much memory it may use and how much of that is left.
It reads the memory of the machine and every cgroup level the process can see, on cgroup v1 and v2.

A runtime memory guard built on the same readings answers, at run time, whether an allocation is safe to make.
A guard lowers the chance of an out-of-memory kill; it does not rule one out.

## Status

Two functions and a guard exist.
Their names are not final, the defaults of the guard are provisional, and the module has no release.
On Linux they read the machine and the cgroup levels.
On Windows and macOS they read the memory of the machine only.
On macOS that read runs with the tests of every change, against `sysctl` and `vm_stat`;
on Windows it has never been run: it is checked by cross-compilation, `go vet` and tests of its decoding on Linux.
On any other platform both functions return `errors.ErrUnsupported` and the guard admits every request.

On macOS the available memory is the free, file-backed and purgeable pages, read through `sysctl`.
Tools that count the free and inactive pages report less, about a tenth of the total on the two machines measured.
oomori builds with the standard library alone, on Go 1.25 or later; its tests use testify.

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
    memlimit.WithRatio(0.85),
)
```

oomori does not set `GOMEMLIMIT` itself.
With a ratio of 85% and the guard's default margin, no measured burst was killed on either target kernel,
and 14% to 18% of a burst that fits was rejected without need.
With a margin of 10% that was 3% to 4%, for one process in its cgroup; see the design's open question 8.

## The guard

```go
g, err := oomori.New() // takes one sample before it returns
if err != nil {
    return err
}
defer g.Close()

r, err := g.TryReserve(int64(len(payload)))
if err != nil {
    return err // oomori.ErrInsufficientMemory, ErrStale, ErrClosed or ErrInvalidSize
}
buf := make([]byte, len(payload))
copy(buf, payload)
r.Release() // once the memory has been written
```

A program that must start even when `New` fails, such as on cgroup v1 with `memory.use_hierarchy` of 0,
can fall back to `oomori.Unlimited()`, a guard that admits every request and reads nothing;
it also stands in for a guard in tests.
Sizes are `int64`, as in `runtime/debug`; a size above the largest `int64` cannot fit in any case.

A background goroutine samples the cgroup levels, the machine and the Go runtime, by default every 100 ms.
The budget is the least room over them minus a safety margin, 20% of the total by default.
The total is the least limit of the cgroup levels, the machine and the bound; `GOMEMLIMIT` is not in it,
so the margin comes on top of whatever room `GOMEMLIMIT` leaves.
With `GOMEMLIMIT` at 85% of the cgroup limit and the default margin,
admission stops once the Go runtime uses about 65% of that limit;
a program whose `GOMEMLIMIT` already keeps room may lower the margin with `WithSafetyMargin`.
`Available`, `CanAllocate` and `TryReserve` load atomic values and nothing else:
no file read, no system call, no lock, no allocation.
A released amount comes back on the next sample that began after the release,
so the kernel has seen the memory charged by then.
`Reserve` waits for room until its context is done, in line behind the calls to `Reserve` that came before it.
Where `GOMEMLIMIT` leaves less room than the cgroup, the free heap the Go runtime holds counts as room,
since the runtime reuses it or returns it before it passes the limit.
Dropped buffers still count as used until the runtime collects them,
and the guard can stop admitting before the heap grows enough for the runtime to do so.
So the guard calls `debug.FreeOSMemory` itself, on a goroutine of its own:
when the room left is less than the garbage it estimates the Go heap to hold,
when the room is less than the whole heap and the runtime has not collected for 30 seconds,
and when the first `Reserve` in line has waited two samples.
The estimate does not see what was dropped since the last collection,
so after a large cache is dropped a program that allocates nothing more can wait 30 to 45 seconds for the room,
and up to 2 minutes where the heap was all live for a long time before,
when the runtime's own collection, 2 minutes after its last, is what finds the drop;
up to 3 with `GOGC` off, when only the guard does.
A call to `Reclaim` after the drop finds the room in under a second.
The guard waits at least 20 times as long as a call took before the next one,
and doubles the wait after each call it makes on its own while memory stays short, up to 30 seconds;
the wait returns once memory has not been short for as long as it is.
A `Reserve` that waits is held by the same wait.
So a process held at the margin of its memory is admitted about what one call in 30 seconds returns:
it should shed and call `Reclaim`, which is not held by that wait.
`WithMaxFreeGap` lowers the 30 seconds, for more processor time.
While the room stays less than the whole heap,
the 30 seconds of the second case double after each such call, up to 2 minutes.
The call is a full collection, which over a large live heap rich in pointers takes a second or more;
`WithoutFreeOSMemory` turns it off, and `Stats` counts the calls and those that helped.
With it off,
a process that holds more free memory in its heap than its budget reads a normal level until the container fills,
and a critical one in the next sample.
Each guard keeps its own account:
two guards in one process do not see each other's reservations and can admit against the same room,
so create one guard and share it.
Separate processes in one cgroup, such as a server and its plugins, each keep their own account:
only the cgroup's readings tie them together, so what one admits reaches the others once it is written and sampled.
The safety margin is what covers the gap:
size it to the sum, over the other processes, of what each can admit within one interval,
or within the stale age when a sampler falls behind, plus what each holds in reservations or released before writing.
A path that calls only `CanAllocate` holds nothing, so its peak within an interval counts in full.
Giving each process its own share of the limit as `GOMEMLIMIT`, through `memlimit` with a ratio per process,
bounds each one by itself, since the guard's Go runtime term counts only its own process.
Leave part of the limit out of the shares for memory the Go runtime does not count, such as cgo,
and lower the margin with `WithSafetyMargin`: it is a fraction of the limit, not of the share.
Two processes with 40% each and a margin of 5% were never killed in the measurements;
a busy process cannot borrow the share of an idle one.
The shares matter most to processes that only ask with `CanAllocate`:
two of them with `GOMEMLIMIT` at 90% of the limit each were killed in about a quarter of the runs.
A share needs the number of processes to be known before they start;
where it is not, reserve the large allocations with `TryReserve`,
and bound, in each process, how much it can admit within one interval of the guard;
for requests that are written and dropped within that time, that is what it has in flight at once.
A reservation bounds one process, not the sum:
two processes that reserve each admit up to their own budget against the same room.
What the other processes can admit within one interval has to stay under the safety margin;
by that rule, with N processes, each keeps to the margin divided by N − 1.
Two reserving processes whose requests in flight came to 0.63 of the margin were refused and never killed,
over an hour at the margin;
with 2.5 times the margin 19 of 20 runs of 3 minutes were killed.
Three processes and ten kept to the same rule were not killed either, in 20 runs of 3 minutes of each.
No setting of the guard covers requests in flight above that.
Each also runs its own sampler, and the cost of sampling grows with the number of processes.
Under a CPU limit of 300 millicores, ten guarded processes sampling every 100 ms
took 7% to 9% of the quota on the target kernels,
and every 500 ms under 2%.
Where memory is short and every heap is all live, each guard also asks for a collection,
after 30 s and then at a wait that doubles to 2 minutes:
over 10 minutes ten guards sampling every 500 ms took 2% to 3% of the quota, beyond the same processes without a guard.
Where the processes instead allocate and drop as fast as the guards admit, held at the margin,
nearly every call helps, and each guard calls once in 30 seconds once its wait has grown:
net of the callers' own retries, the guards of three such processes took about 2% of one processor,
and those of ten 3% to 4% of 300 millicores, beyond the same work done with twice the memory.
A caller that asks again 10 ms after each refusal spends more than that on asking.
With many processes under a small CPU limit, `WithInterval(500 * time.Millisecond)` keeps the cost small;
the stale age grows with it to 5 s.
`Stats` reports the state, the readings of each level, the tightest term and what is held.

A guard whose samples fail keeps answering from an amount that only falls.
When no sample has succeeded for the stale age, 10 intervals by default, it rejects every request with `ErrStale`,
or admits them without accounting under `WithStalePolicy(oomori.StaleAdmit)`.
A pipeline that drops what the guard rejects drops everything while the guard is stale under the default,
and may prefer `StaleAdmit`.
`WithMemoryLimit` and `WithMemoryLimitString` give the guard an upper bound beside `OOMORI_MEMORY_LIMIT`;
the least applies.

## Shedding before a rejection

```go
if g.Level() != oomori.LevelNormal {
    queue.DropOldest(step) // the program's own shedding
    r, err := g.Reclaim(ctx)
    if err == nil && !r.Collected {
        retryReclaimAfter(r.RetryAfter)
    }
}
```

`Level` says how close the budget is to nothing: `LevelNormal`, `LevelLow` or `LevelCritical`.
It loads one atomic value, like `Available`.
The level is low once the budget of the last sample is under 10% of the total, and critical once it is 0 or less;
it returns to normal when the budget is back over 12% of the total, so that it does not flap around the line.
The level is read at each sample,
so usage that grows by more than those 10% between two samples can take it from normal to critical with no low between:
do at critical what you do at low, and more.
Measured, no process skipped low where the band was twice the growth between two samples,
and 1 in 200 did where it was once that growth:
widen the band with `WithLowLevel` where the usage can grow by more than 5% of the total in an interval.
A process that holds a free heap nearly as large as its budget can also read critical with no low before,
when other processes fill the container.
Its guard then returns the free heap and the level is back at normal with the next sample;
under `WithoutFreeOSMemory` it stays critical.
`WithLowLevel` and `WithLevelHysteresis` change the two fractions.
The level follows the budget, not the available amount: reservations that are held do not move it.
A sample that fails, a stale guard and a closed guard keep the level they had,
so read `Stats().State` to tell a stale guard from a healthy one.

A program that sheds when the level leaves normal sheds before a request is rejected.
The level turns low about a tenth of the total, divided by the rate at which the usage grows, before the first rejection:
in 1 GiB that was 10 s at 10 MiB a second, 2 s at 50 and half a second at 200.

Shedding alone does not give the room back: what was dropped still counts as used until the runtime collects it.
`Reclaim` asks the guard for a collection that returns memory to the system,
waits for it and for a sample taken after it, and reports the available amount then.
Callers that arrive before the collection begins share it.
A caller that arrives while one runs, or too soon after the last one, returns at once with `Collected` false
and `RetryAfter`, the time after which a call collects; the guard also makes one call of its own for it at a later sample.
The collection runs on the guard's goroutine, but it is a full collection of the process:
over a live heap of 128 MiB rich in pointers it held the caller about 50 ms on one processor
and 100 to 200 ms under a CPU limit of 300 millicores;
over 416 to 493 MiB, 54 to 130 ms and 308 to 499 ms.
Call it after shedding a batch, not after every dropped item.
It is not a way to try a refused request again:
where several goroutines, or several processes, ask for large amounts at once,
the room `Reclaim` makes is seen by all of them.
Two processes in 256 MiB with 4 goroutines each asking for 16 to 32 MiB, calling `Reclaim` after a refusal,
were killed in every run when they asked with `CanAllocate` alone, and in about half the runs with `TryReserve`.
`Reclaim` collects under `WithoutFreeOSMemory` too, which stops only the calls the guard makes by itself.
Small objects dropped here and there among live ones leave their pages in use:
`Reclaim` then reports no more room than before, and the available amount does not rise,
although the runtime reuses the freed slots for objects of the same size.
Dropping a queue from its oldest end does not change that:
a queue of 64-byte objects was reported in full where it had been allocated alone,
and not at all where an object that stays live had been allocated after each of its own.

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
- The limit of the Go runtime, `GOMEMLIMIT`, in the two functions; the guard does count it.
- cgroup v1 with `memory.use_hierarchy` set to 0 is refused with an error, not handled.

## Documentation

- [docs/spec.md](docs/spec.md): what oomori must do.
- [docs/design.md](docs/design.md): how, and the known blind spots.
- [docs/plans/](docs/plans/): the work in progress.
