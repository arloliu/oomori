# One gap between the guard's own calls, with a ceiling: the confirmation

- Date: 2026-12-04
- Kind: measurement on a real kernel
- Kernel: 6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2, under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revision: the library, the probe and the cells of `4e6c0a0`

## Question

[Plan 019](../plans/019-one-gap-with-a-ceiling.md) builds the cap that
[plan 017](../plans/017-gap-that-doubles-while-the-room-stays-short.md) measured in a variant
([report](2026-12-04-gap-that-doubles.md)), as one gap where the variant kept two.
Does the rule as built call as rarely as the variant, cost what it cost,
and leave the cost over heaps that are all live within the aims of the [specification](../spec.md)?

By the owner's choice of 2026-12-04 the confirmation is a small set of runs on one kernel.

## Method

`kerneltest/guest/vm.sh oom` on the guest;
each run is the probe and its spawned copies in a new transient systemd scope.
`GOMEMLIMIT` is 90% of the memory limit in every process, and the margin the default of 20%.
The ceiling is the default of 30 s, and in one run 5 s, set with `WithMaxFreeGap`.

The cells and their readings are those of the reports named:

- `herdgap`, of the report above:
  3 processes under one processor and 10 under 300 millicores, held at the margin for 300 s,
  each guarded run followed by the control and by the control that waits as a refused caller does.
  2 pairs of each.
  A pair counts where no process was killed and the guest had under 100 ms of steal time in every 10 s.
- `costlong`, of [plan 011](../plans/011-net-calls-and-reclaim-gap.md)
  ([report](2026-12-01-net-backoff-and-reclaim-gap.md)):
  the same two sets of processes with heaps that are all live, short of room, for 600 s, and the same without a guard.
  Once.
- `gapwaiters`, of the report above:
  requests of 150 MiB that wait on one another for 120 s, nothing for 200 s, and again for 60 s.
  Once under each ceiling.
- `gapdrop`, of the report above: a cache of 160 MiB dropped after 100 s at the margin, with no call to `Reclaim`,
  and 300 MiB asked for with `TryReserve` every 10 ms or with a `Reserve` that waits.
  Once each.

The host's load was logged every 10 s.

## Result

No process was killed in any run.

### Processes held at the margin

Calls to `debug.FreeOSMemory` by each process in 300 s, and the cost as a share of the CPU limit.
The variant's figures are those of its 3 and 2 pairs on 6.8 under 30 s.

| Processes | | Calls by a process | Cost against the control | Net of the loop | Costliest 10 s against the control that waits |
|---|---|---|---|---|---|
| 3 | pair 1 | 11 to 13 | not counted | not counted | +1.7% |
| 3 | pair 2 | 12 to 14 | 4.4% | 2.0% | +3.1% |
| 3 | the variant | 12 to 13 | 4.4% to 4.7% | 1.7% to 2.2% | +1.9% to +3.7% |
| 10 | pair 1 | 10 to 20 | 16.7% | 3.9% | +4.1% |
| 10 | pair 2 | 11 to 15 | 16.4% | 3.0% | +3.7% |
| 10 | the variant | 10 to 44 | 17.0% to 17.5% | 2.5% to 4.6% | +3.5% to +5.7% |

- With 3 processes one process of six made 14 calls, one more than any process of the variant.
  Its first calls were short and its gap began lower:
  it called 1, 2, 5, 11, 21 and 42 s into the run and every 30 s from there.
  Every process, with 3 and with 10, called once in 30 to 31 s from 110 s into the run on.
- With 10 processes two processes of one run made 18 and 20 calls:
  as read from the timing, their gap returned in the first 90 s, when the room was not short for as long as the gap was;
  from 108 s on they called every 30 s as the others did.
- All calls helped but at most one in a process with 3 processes, and at most three with 10.
- The control of pair 1 with 3 processes had 400 ms of steal time in one window,
  while the host's load average was up to 4.5, so the pair does not count.
  Against its control that waits, by plain difference, the guards took 1.7% of the limit, and 1.9% in pair 2.
- The longest time a process went without an admission was 11.5 to 28.5 s.

### Heaps that are all live

Over 590 s, guards less the same processes without a guard; one run of each.

| | Calls by a process | None helped | Cost, % of the limit | Aim | Costliest 10 s, with guards and without |
|---|---|---|---|---|---|
| 3 processes, one processor | 3 to 4 | yes | 0.8 | 2 | 341 ms and 341 ms |
| 10 processes, 300 millicores | 2 to 3 | yes | 1.9 | 5 | 384 ms and 456 ms |

The steal time was at most 10 ms in a window.
Before the rule the same cells took 0.7% and 0.8%, and 2.0% and 2.2%, with 2 to 3 calls
([measured](2026-12-03-what-a-sample-allocates.md)).

### Waiters that follow one another

How long each request waited, in seconds, in the order they were asked;
the first of a run and after the quiet time fits.

| Ceiling | Before the quiet time | After it | Calls | Processor time of the scope |
|---|---|---|---|---|
| 30 s | 0.1, 2.9, 5.8, 11.4, 22.9, 30.1, 30.1, 30.1 | 3.3, 6.2, 12.3, 24.5 | 14 | 3.1 s |
| 5 s | 0.2, 1.3, 2.6, 5.1, and 22 more of 5.1 | 0.1, 1.7, 3.3, 5.1, and 9 more of 5.1 | 40 | 6.0 s |

- The waits double to the ceiling, and none is longer than the ceiling and a call: 30.1 s and 5.1 s.
- After the quiet time of 200 s the gap had returned under both ceilings.
  Under 30 s the first waiter after it was served by the second of two calls.
- Under 30 s the first request that waited on another waited 2.9 s, and 3.3 s after the quiet time,
  where the variant's waited 1.4 s and 1.7 s; under 5 s, 1.3 s and 1.7 s.
  Why the gap began twice as long in that run was not examined.
- Under 5 s the process was served 41 requests where it was served 14, for twice the processor time of the run of 380 s,
  the probe's own work included.

### A cache dropped while the gap is at its ceiling

| Asked by | Admitted after the drop | The guard's last call before the drop | From that call to the next |
|---|---|---|---|
| `TryReserve` | 28.2 s | 1.9 s before | 30.0 s |
| `Reserve` | 29.5 s | 0.5 s before | 30.0 s |

Both were admitted at the guard's next call, as under the variant, 29.6 s and 29.1 s.

## Conclusion

1. **In the cells run, the rule as built calls as the variant did.**
   At the margin a process calls once in 30 s once its gap has grown, which takes up to 110 s;
   in 300 s that was 11 to 14 calls with 3 processes and 10 to 20 with 10.
   The plan's bound of 12 to 13 calls with 3 processes is missed by one call in one process, in the first seconds of a run.
2. **The cost is the variant's.**
   Net of the loop of a refused caller the guards took 2.0% of the limit with 3 processes and 3.0% and 3.9% with 10.
   By the specification the guards are not judged by these figures at the margin.
3. **Over heaps that are all live the cost is within the aims**, 0.8% against 2% and 1.9% against 5%,
   and the costliest 10 s is not above that without a guard.
4. **A lower ceiling admits more for more processor time**:
   under 5 s about three times the requests for twice the time, in one run.
5. A waiter that follows others, and a cache dropped with no call to `Reclaim`, wait up to the ceiling,
   as measured for the variant.

## Limits

- One kernel, and one or two runs of each cell: the figures confirm those of the variant and are not a distribution.
  5.4 was not run on this revision.
- With 3 processes one pair of two counts.
- `gapbursts` and the cells of earlier plans were not run again; the rule's unit tests cover the return of the gap.
- Read from the rule, and not run: where the built rule departs from the variant.
  After a call of the net that did not help the gap is the ceiling,
  and a call of the guard's own that helps no longer returns it.
  So a burst that begins with such a call, after a quiet time over heaps that are all live,
  gets one call in 30 s for as long as memory stays short;
  in the variant the gap grew again from 20 times a call after the first 30 s.
- The ceiling of 5 s was run in `gapwaiters` only: what it costs several processes held at the margin is not measured.
