# What does the sampling interval cost, and where does an idle guard's processor time go?

- Date: 2026-11-27
- Kind: measurement on one development machine
- Machine: Linux 6.17, 32 hardware threads, cgroup v2, Go 1.26.8
- Probe: `kerneltest/probe/guard`, modes `idle` and `control`, and `BenchmarkSampleLive` and `BenchmarkSampleLiveCold`,
  each in a transient user scope with a memory limit, five cgroup levels deep

## Question

[An idle guard](2026-11-27-sampler-cost-and-failures.md) spent 242 to 338 µs of processor time per sample,
while a sample in a loop took 54 µs.
How much of that is the runtime, how much the wake-ups of the sampler and the watchdog, and how much the sample?
How does the cost change with the interval?

## Method

- `control` with no goroutine: the processor time of a Go process that only sleeps, 30 s.
- `control` with 2 goroutines that wake on a ticker every interval and do nothing, as the sampler and the watchdog do without their work.
- `idle`: a guard alone in the process.
- Each of the last two for 20 s at 10, 25, 50, 100, 250 and 500 ms and 1 s;
  the processor time is that of the process, by `getrusage`, divided by the elapsed time over the interval.
  A second pass at 100 ms and 1 s printed user and system time apart.
- `BenchmarkSampleLive`: `sample()` in a loop;
  `BenchmarkSampleLiveCold`: the same with 100 ms between two samples, untimed.
  100 samples each, three times.
- A guest of the other measurements kept about one hardware thread busy throughout.

## Result

The process that only sleeps spent 0.0005% of one core.

| Interval | 2 tickers, per wake-up | Guard, per sample | Guard, share of one core |
|---|---|---|---|
| 10 ms | 38.5 µs | 191.5 µs | 1.92% |
| 25 ms | 38.9 µs | 255.9 µs | 1.02% |
| 50 ms | 49.0 µs | 250.2 µs | 0.50% |
| 100 ms | 46.6 µs | 272.3 µs | 0.27% |
| 250 ms | 48.6 µs | 284.1 µs | 0.11% |
| 500 ms | 49.3 µs | 243.2 µs | 0.049% |
| 1 s | 50.2 µs | 341.0 µs | 0.034% |

User and system time apart, per wake-up or sample:

| Interval | 2 tickers, user | 2 tickers, system | Guard, user | Guard, system |
|---|---|---|---|---|
| 100 ms | 24.3 µs | 10.3 µs | 132.7 µs | 221.4 µs |
| 1 s | 0 | 47.2 µs | 21.2 µs | 304.0 µs |

One sample, wall time: 58 to 65 µs in a loop, 157 to 203 µs with 100 ms between two samples.

## Conclusion

The runtime's own background work is negligible.
The wake-ups of two goroutines cost 35 to 50 µs per interval.
The rest, about 200 to 300 µs, is the sample itself, and most of it is system time:
a sample after 100 ms of sleep takes about three times as long as one in a loop.
That the system time per sample grew from 221 µs at 100 ms to 304 µs at 1 s is consistent with work the kernel defers
until a cgroup's statistics are read, such as folding per-processor counters together;
this is inferred and was not traced.

Per sample the cost is roughly constant, so the share of one core falls as one over the interval:
about 2% at 10 ms, 1% at 25 ms, 0.5% at 50 ms, 0.3% at 100 ms, 0.1% at 250 ms.
The gate of less than 1% of one core holds from 50 ms upward.

## Limits

- One machine; one guest kept about one hardware thread busy.
- 20 s a point; the per-sample numbers vary by about a quarter from run to run, as the two passes at 100 ms show.
- The kernel's part was not traced, so its cause is an inference.
