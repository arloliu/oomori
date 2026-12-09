# Several processes in one container

Separate processes in one cgroup, such as a server and its plugins, each run a guard of their own.
Only the readings of the cgroup tie them together:
what one admits reaches the others once it is written and sampled.
Until then they can admit against the same room, and **the safety margin is what covers the gap**.

!!! warning "No setting of the guard covers requests in flight above the margin"
    Size what each process can admit, or the guards cannot help.

## Checklist

1. One guard in each process.
2. Size the margin for what the other processes can admit within one interval.
3. If the number of processes is fixed, give each a share of the limit as `GOMEMLIMIT`.
4. If it is not, reserve the large allocations and bound what each process has in flight.
5. With many processes under a small CPU limit, sample every 500 ms.

## What the margin has to cover

The sum, over the other processes, of:

- what each can admit within one interval, or within the stale age when a sampler falls behind;
- what each holds in reservations, or released before writing.

A path that calls only `CanAllocate` holds nothing, so its peak within an interval counts in full.

## The number of processes is known: a share for each

Give each process its own share of the limit as `GOMEMLIMIT`, through automemlimit with a ratio for each process.
A share bounds a process by itself, since the Go runtime term of a guard counts only its own process.

```go
// Two processes: each takes 40% of the limit.
// Set is the entry point of automemlimit v1; v0.7 calls it SetGoMemLimitWithOpts.
memlimit.Set(
    memlimit.WithProvider(oomori.TotalMemory),
    memlimit.WithRatio(0.4),
)

g, err := oomori.New(oomori.WithSafetyMargin(0.05))
```

- The shares together have to stay under the limit.
- Leave part of the limit out of the shares for memory the Go runtime does not count, such as cgo.
- Lower the margin: it is a part of the limit, not of the share.
- A busy process cannot borrow the share of an idle one.

Two processes with 40% each and a margin of 5% were never killed in the measurements.
Two that only asked with `CanAllocate`, with `GOMEMLIMIT` at 90% of the limit each, were killed in about a quarter of the runs.

## The number is not known: bound what is in flight

A share has to be set before a process starts.
Where processes come and go:

- **Reserve the large allocations** with `TryReserve`.
- **Bound what each process can admit within one interval of the guard:**
  the sizes of all the requests it starts in that time, added up.
  With N processes, each keeps to the margin divided by N − 1.

A reservation bounds one process, not the sum:
two processes that reserve each admit up to their own budget against the same room.

| Requests in flight in the other processes | Result |
|---|---|
| 0.63 of the margin, 2 processes | refused, and never killed, over an hour at the margin |
| the same rule, 3 processes and 10 | not killed in 20 runs of 3 minutes of each |
| 2.5 times the margin, 2 processes | 19 of 20 runs of 3 minutes were killed |

## `Reclaim` is not a retry

Where several processes ask for large amounts at once, all of them see the room a `Reclaim` makes.
Two processes in 256 MiB with 4 goroutines each asking for 16 to 32 MiB, calling `Reclaim` after a refusal,
were killed in every run when they asked with `CanAllocate` alone, and in about half the runs with `TryReserve`.
Shed by the level, then reclaim once for the batch.

## Sample less often

Each process runs its own sampler, so the cost of sampling grows with the number of processes.
With many processes under a small CPU limit, use `WithInterval(500 * time.Millisecond)`;
the stale age grows with it to 5 s, and the margin then has to cover what each process admits in 500 ms.
[A small CPU limit](small-cpu.md) has the figures.
