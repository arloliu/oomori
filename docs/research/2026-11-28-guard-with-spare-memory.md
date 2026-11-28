# The guard on the target kernels with the spare memory counted

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest;
  both under QEMU with KVM, 4 GiB, 2 processors
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in
- Revision: `f0764f4`, which counts the spare memory as room

Superseded in part: that rule was replaced by plan 006, as [2026-11-28-spare-memory-under-retained-growth.md](2026-11-28-spare-memory-under-retained-growth.md) reports; its runs were made again in [2026-11-29-guard-with-bound-spare.md](2026-11-29-guard-with-bound-spare.md).

## Question

Plan 004 changed the rule of the Go runtime layer:
the free heap, and with `GOMEMLIMIT` set the objects made since the last collection, now count as room.
The design asks for the verification of plan 003 to be run again after such a change.
Do the guard's runs on the target kernels still hold?

## Method

`kerneltest/guest/vm.sh guard burst stall unhelpful deep cost rename` on each guest, as in
[the earlier runs](2026-11-28-guard-reruns-on-target-kernels.md), each in a systemd scope of 2 GiB.
The unit tests of plan 003 passed at the same revision, with the race detector.
The hour of load and the observer of the mounts were not run again:
the change touches how a budget is computed from a sample, not how a sample is taken or fails.

## Result

### How far the runtime outgrew what was made

In every one of the 12 burst runs on each kernel, the Go runtime grew at most 0.09% of the total beyond what was made,
as in the earlier runs, where the most was 1.04%.

In the stall part, with the scope's limit only and the calls on,
it grew up to 12.5% of the total beyond what was made in one tick on 6.8 and 15.6% on 5.4, against 6.3% and 0.02% before; at the 99th percentile 0% in both.
The free heap counts as room now, and an allocation it cannot hold in one piece makes the runtime map more;
that this is the cause is inferred, not measured.

### The stall of a waiting `Reserve`

16 goroutines of 64 MiB for 150 s:

| Kernel | Terms | `WithFreeOSMemory` | Admissions, before → now | Widest gap between two admissions, before → now |
|---|---|---|---|---|
| 5.4 | `GOMEMLIMIT` and bound | off | 1161 → 16413 | 2 min 9 s → 100 ms |
| 5.4 | `GOMEMLIMIT` and bound | on | 9355 → 17477 | 101 ms → 100 ms |
| 5.4 | scope's limit only | off | 14062 → 6991 | 109 ms → 1 min 40 s |
| 5.4 | scope's limit only | on | 14013 → 14370 | 402 ms → 1.0 s |
| 6.8 | `GOMEMLIMIT` and bound | off | 750 → 16527 | 2 min 18 s → 100 ms |
| 6.8 | `GOMEMLIMIT` and bound | on | 9413 → 17531 | 101 ms → 99 ms |
| 6.8 | scope's limit only | off | 1149 → 4124 | 2 min 17 s → 2 min 0 s |
| 6.8 | scope's limit only | on | 13842 → 15531 | 1.0 s → 1.0 s |

With `GOMEMLIMIT` set, a waiting `Reserve` no longer stalls even with the option off,
and the guard admits about twice as often with it on.
With the scope's limit only, the option is still what ends the stall;
the run on 5.4 without it, which had not stalled before, stalled this time.

With the buffers held 20 s, so that returning memory cannot help:

| Kernel | `WithFreeOSMemory` | Admissions | Widest gap between two admissions |
|---|---|---|---|
| 5.4 | off | 25 | 2 min 20 s |
| 5.4 | on | 54 | 31 s |
| 6.8 | off | 25 | 2 min 20 s |
| 6.8 | on | 56 | 31 s |

As before, the guard backs off while its calls do not help.

### Five levels, the cost and the renamed cgroup

Five levels: 3000 samples on 5.4 and 2999 on 6.8 in 5 minutes of load, none failed, the widest gap 121 ms and 108 ms.
The cost at 100 ms: 344 µs a sample on 5.4 with 3 levels and 299 µs on 6.8 with 2,
against 423 µs and 339 µs before; one run of each.
The cgroup renamed or made again under the same path was followed as before:
the guard stayed healthy and read the new cgroup's limit.

## Conclusion

The guard's runs of plan 003 hold on both target kernels with the spare memory counted,
except that with a cgroup limit only, the runtime outgrew what was made by more than before in single ticks.
With `GOMEMLIMIT` set, counting the spare memory alone ends the stall that needed `debug.FreeOSMemory` before;
with the scope's limit only, the calls are still needed.

## Limits

- One run of each part on each kernel.
- The hour of load and the observer of the mounts were not run again.
