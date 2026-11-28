# The guard on the target kernels with the free heap counted only where GOMEMLIMIT binds first

- Date: 2026-11-29
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest;
  both under QEMU with KVM, 4 GiB, 2 processors
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in
- Revision: `8582720`, with the rule of `feb8f7b`

## Question

Plan 006 changed the rule of the Go runtime layer again:
the objects made since the last collection are no longer spare,
and the free heap counts as room only where the Go runtime layer, without it, leaves no more room than the kernel.
Do the guard's runs of plan 003 still hold?

## Method

`kerneltest/guest/vm.sh guard burst stall unhelpful deep cost rename` on each guest, each run in a systemd scope of 2 GiB,
as in [the run under plan 004's rule](2026-11-28-guard-with-spare-memory.md).

## Result

### How far the runtime outgrew what was made

In 11 of the 12 burst cells on 6.8 and all 12 on 5.4, the Go runtime grew at most 0.08% of the total beyond what was made in one tick;
in one cell on 6.8, 4 goroutines of 64 MiB at 250 ms, 4.17% in one tick.
In the stall part with the calls on, up to 12.5% on 6.8 with `GOMEMLIMIT` and 15.6% with the scope's limit only,
and 4.17% and 12.5% on 5.4; at the 99th percentile at most 0.01% in every cell.

### The stall of a waiting `Reserve`

16 goroutines of 64 MiB for 150 s; admissions, and the widest gap between two admissions,
under plan 003's rule, plan 004's and the rule now:

| Kernel | Terms | Calls | Plan 003 | Plan 004 | Now |
|---|---|---|---|---|---|
| 5.4 | `GOMEMLIMIT` and bound | off | 1161, 2 min 9 s | 16413, 100 ms | 1473, 2 min 0 s |
| 5.4 | `GOMEMLIMIT` and bound | on | 9355, 101 ms | 17477, 100 ms | 13528, 1.06 s |
| 5.4 | scope's limit only | off | 14062, 109 ms | 6991, 1 min 40 s | 14040, 100 ms |
| 5.4 | scope's limit only | on | 14013, 402 ms | 14370, 1.0 s | 8286, 1.05 s |
| 6.8 | `GOMEMLIMIT` and bound | off | 750, 2 min 18 s | 16527, 100 ms | 386, 2 min 24 s |
| 6.8 | `GOMEMLIMIT` and bound | on | 9413, 101 ms | 17531, 99 ms | 7711, 1.06 s |
| 6.8 | scope's limit only | off | 1149, 2 min 17 s | 4124, 2 min 0 s | 14080, 316 ms |
| 6.8 | scope's limit only | on | 13842, 1.0 s | 15531, 1.0 s | 9143, 1.02 s |

With `GOMEMLIMIT` set and the calls off, a waiting `Reserve` stalls again until the runtime's forced collection, as under plan 003's rule:
the objects since the last collection no longer count as room.
With the calls on it never waited much more than a second, on either kernel.
With the scope's limit only and the calls off, it stalled in some runs and not in others, under every rule.

With the buffers held 20 s, so that returning memory cannot help:
18 admissions and a widest gap of 2 min 0 s on 5.4 and 2 min 19 s on 6.8 with the calls off;
45 and 31 s on both with them on.
The guard still backs off while its calls do not help.

### Five levels, the cost and the renamed cgroup

Five levels: 3000 samples on each kernel in 5 minutes of load, none failed, the widest gap 129 ms on 5.4 and 107 ms on 6.8.
The cost at 100 ms: 386 µs a sample on 5.4 and 319 µs on 6.8, 0.39% and 0.32% of one core; at 250 ms, 406 µs and 318 µs.
The cgroup renamed or made again under the same path was followed, and the guard read the new limit.

## Conclusion

The guard's runs of plan 003 hold on both target kernels under the rule of plan 006.
With `GOMEMLIMIT` set, the stall that plan 004's rule had ended without the calls to return memory is back,
so `WithoutFreeOSMemory` stalls a waiting `Reserve` for up to about two minutes again;
with the calls on, which is the default, the widest gap was about a second.

## Limits

- One run of each part on each kernel.
- The hour of load and the observer of the mounts were not run again.
