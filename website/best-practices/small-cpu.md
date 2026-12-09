# A small CPU limit

A container limited to a fraction of a processor, such as 100 or 300 millicores,
pays for the guard out of a small quota.
A query costs almost nothing there either: it loads atomic values.
What costs processor time is the sampler and the collections, and both can be tuned.

!!! note "What was measured"
    The figures on this page were measured under a CPU quota of 300 millicores and under one processor,
    on Linux 5.4 and 6.8.
    Nothing was measured under a smaller quota, such as 100 millicores.
    There the same work takes a larger share of the quota,
    so test the settings below under your own limit and read `Stats` while you do.

## Checklist

1. With several processes, sample every 500 ms, and widen the band of low to match.
2. Keep the default stale age.
3. Call `Reclaim` for a batch, under a deadline.
4. Shed on a refusal; never spin on it.
5. Leave `WithMaxFreeGap` at its default.

## With several processes, sample every 500 ms

Each guard samples every 100 ms by default, and each sample reads a few small files.
Under 300 millicores
([report](https://github.com/arloliu/oomori/blob/main/docs/research/2026-11-29-sampler-under-cpu-quota.md)):

| Processes | Every 100 ms | Every 500 ms |
|---|---|---|
| 1 | about 1% of the quota | about 0.25% |
| 10 | 7% to 9% | under 2% |

```go
g, err := oomori.New(
    oomori.WithInterval(500*time.Millisecond),
    oomori.WithLowLevel(0.2), // only where the usage can grow by more than 5% of the total in 500 ms
)
```

One process at the default interval costs about 1% of a 300-millicore quota,
and keeps the level quick; the interval matters as the processes multiply.
A longer interval has a price:

- **The level reacts later.**
  It is read at each sample, so it can go from normal to critical with no low between
  when the usage grows by more than the band of low in one interval.
  Widen the band with `WithLowLevel` where the usage can grow by more than 5% of the total in 500 ms.
- **The stale age grows with it**, to 5 s.
- **With several processes, the margin covers 500 ms of their admissions**, not 100 ms;
  see [Several processes in one container](several-processes.md).

## Keep the default stale age

A quota that is used up delays the sampler, not stops it.
With the quota used up by other work in every period,
a sample came at most about half an interval late, and no guard went stale.
The stale age of 10 intervals leaves room for that.

## `Reclaim` for a batch, under a deadline

`Reclaim` is a full collection of the process, and a collection is what a small quota feels most.
Over a live heap rich in pointers it held the caller:

| Live heap before the drop | One processor | 300 millicores |
|---|---|---|
| 128 MiB | about 50 ms | 100 to 200 ms |
| 512 MiB | 54 to 130 ms | 308 to 499 ms |

```go
ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
defer cancel()

cache.DropOldest(part)
r, err := g.Reclaim(ctx)
```

- Drop a batch, then call it once; never for each dropped item.
- A heap of byte slices collects far faster than one rich in pointers:
  under 300 millicores one call to return memory took 1.4 to 3.0 ms over 128 MiB of bytes,
  and 100 to 200 ms over 128 MiB of pointers.

## Shed on a refusal; never spin

A caller that asks again 10 ms after each refusal spends more processor time than the guards do.
On a refusal, drop the work or shed and move on.

## The collections the guard makes

The guard returns free memory to the system by itself when it is short of room,
and spaces those calls: at least 20 times as long as the last call took,
and a wait that doubles to 30 s while memory stays short.

- Short of room over heaps that were all live, with 10 processes under 300 millicores sampling every 500 ms,
  the guards took 2.0% to 2.4% of the limit over 10 minutes, beyond the same processes without a guard.
- **Leave `WithMaxFreeGap` at 30 s.**
  A lower ceiling admits a process at the margin more often, for more processor time.
- `WithoutFreeOSMemory()` stops those calls,
  but a process that holds more free heap than its budget then reads a normal level until the container fills,
  and a critical one in the next sample.

The costliest moment is usually not the guard's:
the Go runtime's forced collection, every 2 minutes in every process at once,
took 15% to 16% of a 300-millicore limit in its 10 s, with 10 processes and no guard at all
([report](https://github.com/arloliu/oomori/blob/main/docs/research/2026-12-01-net-backoff-and-reclaim-gap.md)).
