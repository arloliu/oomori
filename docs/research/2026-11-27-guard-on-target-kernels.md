# The guard on the target kernels: cost, bursts, the stall and an hour of load

- Date: 2026-11-27
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-147-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 2 processors, 4 GiB, a single-node Kubernetes cluster running
- Go: 1.26.8, the probe built without cgo and copied in
- Probe: `kerneltest/probe/guard`, run by `kerneltest/guest/vm.sh guard` and `kerneltest/guest/guard.sh`

## Question

The development machine measured the sampler's cost, the Go runtime under bursts, the stall of a waiting `Reserve`
and an hour of load ([cost and failures](2026-11-27-sampler-cost-and-failures.md),
[bursts](2026-11-27-go-runtime-under-bursts.md), [the remedy](2026-11-27-free-os-memory.md),
[the interval](2026-11-27-sampling-interval-cost.md)).
Do the results hold on the two target kernels?

## Method

Every run is a transient systemd scope started as root, with `MemoryMax` and `MemoryLimit` both at 2 GiB.
Read from inside the scope, the limit was 2147483648 on both guests,
through `memory.max` on 6.8 and `memory.limit_in_bytes` on 5.4.
The guard saw 2 levels on 6.8 and 3 on 5.4; the tightest term was the scope's level unless a bound was given.

- cost: `control` with no goroutine for 30 s; then, at 100 ms and 250 ms,
  `control` with 2 goroutines that only wake every interval, and `idle`, a guard alone, 30 s each.
- burst: as on the development machine, with `GOMEMLIMIT` and the bound at 1.5 GiB, 15 s a cell.
- stall: 16 workers of 64 MiB at 100 ms for 150 s, with `GOMEMLIMIT` and the bound at 1.5 GiB and with the cgroup limit only,
  each with `WithFreeOSMemory` off and on.
- stall, repeated on 5.4: the cell of 16 workers of 64 MiB at 100 ms with `GOMEMLIMIT` and the bound at 1.5 GiB,
  30 s a run, five runs with `WithFreeOSMemory` off and five with it on.
- degraded: one process at 100 ms and one at 250 ms side by side for one hour,
  each with 8 goroutines of reservations and 1 that keeps a processor busy, so one of the two processors was busy.

"Beyond the buffers made" is the measure of [the remedy's report](2026-11-27-free-os-memory.md):
growth of the runtime's counted memory beyond the buffers whose making began since the last tick.

## Result

cost, per wake-up or sample, and as a share of one core:

| Kernel | Runtime alone | 2 tickers at 100 ms | Guard at 100 ms | 2 tickers at 250 ms | Guard at 250 ms |
|---|---|---|---|---|---|
| 6.8 | 0.0032% | 92 µs | 325 µs, 0.32% | 96 µs | 367 µs, 0.15% |
| 5.4 | 0.0033% | 153 µs | 386 µs, 0.39% | 161 µs | 419 µs, 0.17% |

burst, over the twelve cells of each kernel:

| Kernel | Rise in one tick, max | Beyond the buffers made, max | Cells whose last admission came more than 1 s before the end |
|---|---|---|---|
| 6.8 | 62.59% | 0.08% | none |
| 5.4 | 66.81% | 1.04% | 16 workers of 64 MiB, at 100 ms (13.1 s) and at 250 ms (14.7 s) |

stall, 150 s:

| Kernel | Limit | `WithFreeOSMemory` | Admissions | GCs | Widest gap between two admissions | Beyond the buffers made, max |
|---|---|---|---|---|---|---|
| 6.8 | `GOMEMLIMIT` and bound | off | 389 | 83 | 2 min 24 s | 0.03% |
| 6.8 | cgroup only | off | 53 | 10 | 2 min 18 s | 3.13% |
| 6.8 | `GOMEMLIMIT` and bound | on | 9223 | 1928 | 0.94 s | 0.03% |
| 6.8 | cgroup only | on | 14194 | 2452 | 0.10 s | 0.07% |
| 5.4 | `GOMEMLIMIT` and bound | off | 9460 | 2012 | 0.10 s | 0.09% |
| 5.4 | cgroup only | off | 14117 | 2453 | 0.44 s | 0.08% |
| 5.4 | `GOMEMLIMIT` and bound | on | 9322 | 1951 | 0.82 s | 0.03% |
| 5.4 | cgroup only | on | 14155 | 2483 | 0.10 s | 0.02% |

The two stalled burst cells on 5.4 ended with a budget of 9.9 MB and 5.5 MB, below one request.
In the first the runtime held 1.13 GB of heap free that it had not returned, with 134 MB live at the last collection;
in the second 805 MB were live at the last collection.

stall, repeated on 5.4: with the option off, the widest gaps were 970, 101, 101, 100 and 101 ms;
with it on, 101, 101, 101, 100 ms and 1.06 s.
No run stalled.

degraded, one hour:

| Kernel | Interval | Samples that succeeded | Samples that failed | Polls in the degraded or stale state | Widest gap between two successes |
|---|---|---|---|---|---|
| 6.8 | 100 ms | 35997 | 0 | 0 | 220 ms |
| 6.8 | 250 ms | 14399 | 0 | 0 | 273 ms |
| 5.4 | 100 ms | 35999 | 0 | 0 | 144 ms |
| 5.4 | 250 ms | 14400 | 0 | 0 | 291 ms |

## Conclusion

The gates hold on both target kernels.
A guard took at most 0.39% of one core at 100 ms and 0.17% at 250 ms.
On the guests the two wake-ups cost 92 to 161 µs, two to three times the development machine's,
which leaves 233 to 271 µs for the sample itself, as there.
No sample failed in an hour at either interval, with one of the two processors busy;
the widest gap between two successes was 291 ms, far inside the stale age.
The runtime grew at most 3.13% of the total beyond the buffers made, against the 20% the gate allows.

The stall happened on both kernels, but not in every run:
on 6.8 in both runs without the remedy;
on 5.4 in two burst cells, and in none of the six other runs of the same 100 ms cell without it.
Whether it happens depends on what the runtime holds when the budget runs out,
dropped buffers not yet collected or collected memory not yet returned.
With `WithFreeOSMemory` on, no run stalled: the widest gap was 0.94 s on 6.8 and 1.06 s on 5.4.
On 6.8 that shows the remedy ending a stall that happened without it.
On 5.4 it does not, since the runs without it rarely stalled either:
there the remedy was not exercised against a stall.

## Limits

- Two processors and 4 GiB a guest; the guard saw 2 and 3 levels, not 5.
- The share of the wake-ups is higher in a virtual machine, and was not compared with bare metal of the same kernels.
- On 5.4 `getrusage` reported no system time for the controls; its user and system split there is not trusted.
- The stall depends on timing, so its absence in one run is not evidence that it cannot happen there.
