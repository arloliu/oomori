# How far does the Go runtime move between two samples during bursts?

- Date: 2026-11-27
- Kind: measurement on one development machine
- Machine: Linux 6.17, 32 hardware threads, cgroup v2, Go 1.26.8
- Probe: `kerneltest/probe/guard`, mode `burst`, run in a transient user scope with a memory limit,
  five cgroup levels deep

Superseded in part: growth beyond the buffers made, a tighter measure than beyond admitted, is in [2026-11-27-free-os-memory.md](2026-11-27-free-os-memory.md).

## Question

The sampler reads the Go runtime once per interval.
Between two samples the runtime can map more memory than the guard has seen.
How far does the memory the runtime counts against `GOMEMLIMIT`, its total minus what it released,
rise between two samples during bursts of allocation, beyond what was reserved in that time?
The starting gate of plan 003 asks that this stays below the default safety margin of 20% of the total.
How far is the last sample from a synchronous `metrics.Read`, and what does that read cost?

## Method

The workload is the author's choice; plan 004 owns the workloads that decide the defaults.
Each of `workers` goroutines repeats:
`Reserve` a buffer of `size` bytes, read the runtime synchronously,
make the buffer and write one byte in every page, release the reservation, keep the buffer 10 ms and drop it.
Every allocation of the workload is reserved first.

A ticker in the probe, at the guard's interval, reads the runtime as the sampler does.
It is not the guard's own sampler: the two run at the same interval and are not aligned.
For each tick the probe records how far the counted memory rose since the tick before,
and how far it rose beyond the bytes admitted between the two ticks.
For each admission it records how far the synchronous read is above the last tick,
and how far beyond the bytes admitted since that tick.
A reservation admitted before a tick whose buffer is made after it counts as growth beyond what was admitted,
so the "beyond admitted" numbers are upper bounds.

`GOMAXPROCS` 32, `GOGC` unset, so 100.
The main set ran with `GOMEMLIMIT` and the guard's bound both at 2 GiB, in a scope limited to 3 GiB,
so the total is 2 GiB.
A second set ran without `GOMEMLIMIT` and without a bound, in a scope limited to 2 GiB, at 64 MiB only.
Each cell of the main set ran 15 s, and each of the second 10 s.
Another measurement, the one of the [sampler under load](2026-11-27-sampler-cost-and-failures.md),
kept 16 of the 32 hardware threads busy throughout.
Every percentage is of the total.

## Result

With `GOMEMLIMIT` and the bound at 2 GiB:

| Interval | Size | Workers | Admissions | GCs | Rise in one tick, max | Beyond admitted, max | Synchronous read above the tick, max | Beyond admitted, max and p99 |
|---|---|---|---|---|---|---|---|---|
| 100 ms | 1 MiB | 4 | 5799 | 1194 | 0.70% | -1.25% | 0.82% | 0.19%, 0.00% |
| 100 ms | 1 MiB | 16 | 22890 | 1335 | 2.14% | -5.67% | 2.21% | 0.32%, -0.05% |
| 100 ms | 16 MiB | 4 | 5407 | 1326 | 8.82% | -18.52% | 11.19% | 0.23%, 0.00% |
| 100 ms | 16 MiB | 16 | 10011 | 632 | 36.21% | -43.48% | 37.06% | 2.35%, 0.00% |
| 100 ms | 64 MiB | 4 | 2387 | 580 | 47.16% | -18.46% | 47.16% | 6.25%, 0.00% |
| 100 ms | 64 MiB | 16 | 25 | 3 | 78.57% | 0.45% | 75.44% | 3.18%, 3.18% |
| 250 ms | 1 MiB | 4 | 5786 | 1143 | 0.68% | -4.20% | 0.80% | 0.20%, 0.00% |
| 250 ms | 1 MiB | 16 | 22927 | 1333 | 1.87% | -17.08% | 2.16% | 0.30%, -0.14% |
| 250 ms | 16 MiB | 4 | 5412 | 1331 | 6.48% | -63.05% | 12.72% | 0.22%, 0.00% |
| 250 ms | 16 MiB | 16 | 4009 | 251 | 39.57% | -40.11% | 48.84% | 2.35%, 0.00% |
| 250 ms | 64 MiB | 4 | 956 | 232 | 50.19% | -27.93% | 50.30% | 0.68%, 0.22% |
| 250 ms | 64 MiB | 16 | 25 | 3 | 78.52% | 0.39% | 72.26% | 0.38%, 0.38% |

Without `GOMEMLIMIT` and the bound, a cgroup limit of 2 GiB:

| Interval | Size | Workers | Admissions | GCs | Rise in one tick, max | Beyond admitted, max | Synchronous read above the tick, max | Beyond admitted, max and p99 |
|---|---|---|---|---|---|---|---|---|
| 100 ms | 64 MiB | 4 | 1581 | 376 | 50.23% | -12.27% | 50.23% | 3.12%, 0.01% |
| 100 ms | 64 MiB | 16 | 162 | 25 | 78.52% | 0.40% | 75.39% | 8.75%, 6.25% |

The rise itself, without the reservations, reached 79% of the total in one interval.

Two runs of 150 s with 16 workers of 64 MiB, at 100 ms, one with `GOMEMLIMIT` and the bound, one with the cgroup limit only:

| Run | Admissions | GCs | Widest gap between two admissions | Tightest term at the end | Budget at the end | Live heap at the last GC | Counted memory at the end |
|---|---|---|---|---|---|---|---|
| `GOMEMLIMIT` and bound of 2 GiB | 115 | 16 | 2 min 7 s | bound | 15.6 MB | 1.07 GB | 1.70 GB |
| cgroup limit of 2 GiB only | 49 | 7 | 2 min 7 s | the scope's level | 23.5 MB | 1.07 GB | 1.69 GB |

In these two runs the rise beyond what was admitted was at most 0.36% between two ticks;
a synchronous read was at most 9.38% above the tick beyond what was admitted, with a 99th percentile of 6.63%,
in the run with `GOMEMLIMIT`, and at most 6.25% in the other.

Over every run, the largest rise beyond what was admitted was 9.38% of the total, and the largest 99th percentile 6.63%,
both at 16 workers of 64 MiB.

`BenchmarkRuntimeRead`, the read of the three values the formula uses: 242 ns, no allocation.

## Conclusion

The gate is met for this workload:
with every allocation reserved first,
the runtime rose at most 9.38% of the total beyond what was admitted between a sample and the next admission,
and at most 0.45% between two ticks, at both intervals.
What the runtime maps for a reserved buffer is the reserved amount itself;
the rest is the runtime's own overhead and the admission-to-allocation window described under Method.
The rise without reservations is bounded only by how fast the workload allocates.

The runs at 16 workers of 64 MiB show something the gate does not ask about: a stall of about two minutes.
The buffers were dropped, but the runtime had not collected them.
The guard counts them, through the runtime's counted memory and through the working set of the cgroup.
The budget fell below one request, so every `Reserve` waited, nothing was allocated,
and nothing triggered a collection until the runtime's forced collection, which runs every two minutes.
That gap matches the widest gap between two admissions.
The same happened with the cgroup limit alone, so it does not depend on `GOMEMLIMIT`.
This is inferred from the numbers above and from what the runtime documents about its forced collection;
the probe did not trace the collector.
It goes against the owner's goal that a `Reserve` gets its room before long, and is put to the owner.

## Limits

- One machine, one workload of the author's choosing, 10 to 15 s a cell apart from the two runs of 150 s,
  and 16 hardware threads busy with another measurement during the main set.
- The ticker is not the guard's sampler.
- The stall needs the dropped buffers to fill most of the budget.
  How often a real workload gets there is a question for plan 004.
- `GOGC` was not varied, and no `debug.FreeOSMemory` or explicit collection was tried as a remedy.
