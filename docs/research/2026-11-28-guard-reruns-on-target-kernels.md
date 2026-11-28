# The guard on the target kernels again: the spacing of its calls, five levels, and the cost

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest;
  both under QEMU with KVM, 4 GiB, 2 processors
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in

## Questions

1. The guard now spaces its calls to `debug.FreeOSMemory` from the end of the last one,
   and backs off while they do not let the first waiter in.
   That rule was run on the development machine only.
   Does it end the stall of a waiting `Reserve` on both target kernels,
   and does it back off when the calls cannot help?
2. The guests had shown two and three cgroup levels.
   Does a guard read five, with the tightest limit in the middle, and stay healthy under load?
3. What does a guard cost a sample now, with the check of membership of cgroup v1?

## Method

`kerneltest/guest/vm.sh guard stall unhelpful deep cost` on each guest, each run in a systemd scope of 2 GiB,
with `kerneltest/probe/guard` built from the code with every change of 2026-11-28.

- stall: 16 goroutines reserve 64 MiB, fill the buffer, hold it 10 ms and drop it, for 150 s at 100 ms,
  with `WithFreeOSMemory` off and on, once with `GOMEMLIMIT` and a bound of 1.5 GiB and once with the scope's limit only,
  as in [the earlier guest report](2026-11-27-guard-on-target-kernels.md).
- unhelpful: 16 goroutines reserve 128 MiB and hold each buffer 20 s, for 150 s,
  with `GOMEMLIMIT` and a bound of 1.5 GiB, so that most of the time the memory in the way is live.
- deep: the scope in `oomori-a-b.slice`, so the levels are `/`, `oomori.slice`, `oomori-a.slice`,
  `oomori-a-b.slice` and the scope, with a limit of 1.5 GiB on `oomori-a.slice`;
  the guard alone for 30 s, then 5 minutes of the hour's load: 8 goroutines of reservations and one busy goroutine.
- cost: the guard alone for 30 s at 100 ms and 250 ms, beside a control that only wakes as often.

## Result

### The spacing of the calls

| Kernel | Terms | `WithFreeOSMemory` | Admissions | Collections | Widest gap between two admissions |
|---|---|---|---|---|---|
| 5.4 | `GOMEMLIMIT` and bound | off | 1161 | 250 | 2 min 9 s |
| 5.4 | `GOMEMLIMIT` and bound | on | 9355 | 1917 | 101 ms |
| 5.4 | scope's limit only | off | 14062 | 2470 | 109 ms |
| 5.4 | scope's limit only | on | 14013 | 2421 | 402 ms |
| 6.8 | `GOMEMLIMIT` and bound | off | 750 | 159 | 2 min 18 s |
| 6.8 | `GOMEMLIMIT` and bound | on | 9413 | 1984 | 101 ms |
| 6.8 | scope's limit only | off | 1149 | 204 | 2 min 17 s |
| 6.8 | scope's limit only | on | 13842 | 2419 | 1.0 s |

Every run that stalled without the option did not stall with it.
The run on 5.4 with the scope's limit only did not stall without the option either.

With the buffers held 20 s:

| Kernel | `WithFreeOSMemory` | Admissions | Collections | Widest gap between two admissions |
|---|---|---|---|---|
| 5.4 | off | 17 | 8 | 2 min 13 s |
| 5.4 | on | 45 | 39 | 31 s |
| 6.8 | off | 18 | 8 | 2 min 18 s |
| 6.8 | on | 45 | 36 | 31 s |

In 150 s with the option on, the collections rose by 31 on 5.4 and 28 on 6.8 over the run without it;
calls once a second would have made about 150.
A waiter first in line while the buffers in the way were live was let in when they were dropped, after up to 31 s.

### Five levels

| Kernel | Levels read | Tightest | Samples in 5 minutes of load | Failed | Widest gap |
|---|---|---|---|---|---|
| 5.4 | 5 | the scope | 2999 | 0 | 123 ms |
| 6.8 | 4 with memory files, and the root | `/oomori.slice/oomori-a.slice` | 2999 | 0 | 105 ms |

On 5.4 the scope is the tightest term.
On cgroup v1 a level's limit is the least of its own and the hierarchy's above it,
so the scope reads the limit of `oomori-a.slice`;
with the process alone in those slices, the two tie, and the process's own level comes first.
That reading of the tie is inferred from the rule, not printed by the probe.

### The cost

| Kernel | Interval | Levels | Processor time per interval, guard | Control | Share of one core, guard |
|---|---|---|---|---|---|
| 5.4 | 100 ms | 3 | 423 µs | 140 µs | 0.42% |
| 5.4 | 250 ms | 3 | 465 µs | 168 µs | 0.19% |
| 5.4 | 100 ms | 5 | 429 µs | | 0.43% |
| 6.8 | 100 ms | 2 | 339 µs | 97 µs | 0.34% |
| 6.8 | 250 ms | 2 | 330 µs | 102 µs | 0.13% |
| 6.8 | 100 ms | 5 | 384 µs | | 0.38% |

On 5.4 the earlier run measured 386 µs a sample at 100 ms with 3 levels and 153 µs for its control.

## Conclusion

1. On both target kernels the spaced calls end the stall of a waiting `Reserve`,
   from about two minutes to a second or less, as on the development machine.
   When the memory in the way is live the guard backs off,
   making about one call in five seconds rather than one a second.
2. A guard reads five levels on both kernels and stayed healthy through 5 minutes of load, with no failed sample.
3. A guard costs about 0.4% of one core at 100 ms on 5.4 and 6.8.
   On 5.4 its time over the control was 283 µs a sample, against 233 µs in the earlier run;
   one run of each does not tell how much of that is the check of membership.

## Limits

- One guest per kernel, one run of each case.
- The load was cut to 5 minutes for five levels.
- The cost of reading `tasks` was not measured apart, nor on a cgroup with many threads.
