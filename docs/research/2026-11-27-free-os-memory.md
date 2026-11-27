# Does debug.FreeOSMemory end the stall of a waiting Reserve?

- Date: 2026-11-27
- Kind: measurement on one development machine
- Machine: Linux 6.17, 32 hardware threads, cgroup v2, Go 1.26.8
- Runs: in a transient user scope with a memory limit, five cgroup levels deep

Superseded in part: what a call costs with a live heap beyond 1 GiB is measured in [2026-11-27-free-os-memory-large-heap.md](2026-11-27-free-os-memory-large-heap.md).

## Question

[The burst runs](2026-11-27-go-runtime-under-bursts.md) found a `Reserve` that waited about two minutes:
dropped buffers the runtime had not collected filled the budget,
and nothing triggered a collection until the runtime's forced one.
Which call gives the room back, and does calling it while a `Reserve` waits end the stall?

## Method

1. A program allocated 16 buffers of 64 MiB, wrote one byte in every page and dropped them.
   After each step it read the counted memory of the runtime, its total minus what it released,
   the heap free, `VmRSS` of `/proc/self/status` and `memory.current` of its cgroup:
   after the drop, after `runtime.GC()`, and after `debug.FreeOSMemory()`.
   It ran with and without `GOMEMLIMIT=2GiB`, in a scope limited to 3 GiB.
2. A copy of the burst probe, outside the repository, gave each `Reserve` a context of two intervals;
   when that ended, it called `debug.FreeOSMemory()`, at most once a second, and tried again.
   This is the caller's side of the rule the guard now follows.
   16 workers of 64 MiB, 100 ms, 150 s, once with `GOMEMLIMIT` and a bound of 2 GiB in a 3 GiB scope,
   once with a cgroup limit of 2 GiB only.
3. The burst probe of the repository with `-free`, which turns `WithFreeOSMemory` on, against the same run without it:
   16 workers of 64 MiB, 100 ms, 30 s, `GOMEMLIMIT` and a bound of 2 GiB in a 3 GiB scope.
   It also records growth beyond the buffers whose making began since the last tick,
   which is what the guard has not accounted for:
   the runtime maps a buffer when it is made, and its reservation is held from admission until a sample after its release.

## Result

1, in MiB, without `GOMEMLIMIT`; with it the numbers differ by 1 MiB at most:

| Step | Counted | Heap free | `VmRSS` | `memory.current` |
|---|---|---|---|---|
| 1 GiB live | 1033 | 0 | 1029 | 1033 |
| dropped | 1033 | 0 | 1029 | 1033 |
| after `runtime.GC()` | 1033 | 1024 | 1029 | 1033 |
| after `debug.FreeOSMemory()` | 9 | 0 | 5 | 8 |

2:

| Run | Admissions | Widest gap between two admissions | Calls | Longest call | Time in calls |
|---|---|---|---|---|---|
| without the remedy, `GOMEMLIMIT` and bound (from the burst report) | 115 | 2 min 7 s | 0 | | |
| without the remedy, cgroup limit only (from the burst report) | 49 | 2 min 7 s | 0 | | |
| with it, `GOMEMLIMIT` and bound | 3439 | 1.06 s | 137 | 72 ms | 6.8 s |
| with it, cgroup limit only | 3483 | 1.07 s | 137 | 61 ms | 6.6 s |

3:

| `WithFreeOSMemory` | Admissions | GCs | Growth beyond the buffers made, max and p99 |
|---|---|---|---|
| off | 25 | 2 | 0.39%, 0.39% |
| on | 745 | 95 | 0.34%, -2.79% |

The run without the option admitted its 25 requests in the first second and none after.

## Conclusion

`runtime.GC()` alone gives nothing back that the guard can see:
the collected memory becomes heap free, still mapped and resident, and every term counts it.
`debug.FreeOSMemory()` returns it, and every term falls.
Calling it once the first waiter has waited two intervals, at most once a second,
brought the widest gap between admissions from about two minutes to about one second, which is the limit on the calls.
Each call took at most 72 ms with a live heap of about 1 GiB.

Measured against the buffers actually made, the runtime grew at most 0.39% of the total beyond what the guard accounts for.
The 21.88% the scratch copy recorded against the bytes admitted is that measure's upper bound:
it counts a buffer admitted before a tick and made after it, whose reservation the guard holds.

## Limits

- One machine; the stall itself needs dropped buffers to fill most of the budget.
- The live heap was small; a collection over a large live heap takes longer, and was not measured.
- Run 2 is the caller's side of the rule, not the guard's own goroutine; run 3 is the guard's, for 30 s only.
