# The sampler under a CPU quota of 300 millicores

- Date: 2026-11-29
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revision: `bbcaa50`

## Question

What does the guard's sampling cost a pod limited to 300 millicores that holds several guarded processes,
and does each guard stay fresh when the quota is used up?
Plan 008 asks it.

## Method

`kerneltest/guest/vm.sh guard quota` on each guest.
Each cell is one transient systemd scope with `CPUQuota=30%`, the CFS quota of a 300m limit,
and a memory limit of 2 GiB, running 1, 6 or 10 probe processes for 2 minutes:

- control: the Go runtime alone in each process, no guard;
- idle: each process with its own guard at 100 ms or 500 ms and nothing else to do;
- busy: the same guards beside a shell loop that uses the whole quota,
  each process polling its guard's `Stats` every 50 ms for the age of the last successful sample.

At the end the scope's `cpu.stat` gives the processor time used and the time throttled,
through `cpu.stat` on 6.8 and `cpuacct.usage` with `cpu.stat` on 5.4.
The quota over 2 minutes is 36 s of processor time.
The share of the quota a cell's guards take is the scope's usage less its control's, over 36 s.

Last, one process under the same quota made a live heap of 128 MiB and dropped as much,
then called `debug.FreeOSMemory` three times; once with a heap of byte slices and once with one rich in pointers.

## Result

### The share of the quota, idle

| Processes | Interval | 6.8 | 5.4 |
|---|---|---|---|
| 1 | 100 ms | 0.99% | 1.22% |
| 1 | 500 ms | 0.22% | 0.26% |
| 6 | 100 ms | 4.24% | 5.20% |
| 6 | 500 ms | 0.95% | 1.07% |
| 10 | 100 ms | 6.76% | 8.57% |
| 10 | 500 ms | 1.52% | 1.85% |

No idle cell was throttled.
One sample cost about 300 µs on 6.8 and 370 µs on 5.4, near the cost without a quota
([report](2026-11-27-guard-on-target-kernels.md));
the cost grows with the number of processes and falls with the interval.

### Freshness with the quota used up

Every busy cell was throttled in all of its periods, 87 to 126 s throttled over 2 minutes.
No guard went stale and none was polled unhealthy.
The oldest a last successful sample got, which bounds the widest gap between two,
was 151 ms at 100 ms and 550 ms at 500 ms, on both kernels:
under a quota used up, a sample came about half an interval late at worst, against a stale age of 10 intervals.
The guards used 0.34 s to 2.2 s of processor time in these cells, at most 6.2% of the quota, with 10 processes at 100 ms.

### One call to return memory

| Heap | Kernel | Wall time of a call | Processor time | Widest pause |
|---|---|---|---|---|
| bytes | 6.8 | 1.8 to 3.0 ms | 2.0 to 3.9 ms | 57 µs |
| bytes | 5.4 | 1.4 to 1.7 ms | 1.6 to 2.8 ms | 33 µs |
| pointers | 6.8 | 200 ms | 53 to 58 ms | 101 ms |
| pointers | 5.4 | 100 to 199 ms | 33 to 59 ms | 49 µs |

Over the heap of pointers the scope was throttled 1.9 s on both kernels across the whole run,
the making of the heap included; over the heap of bytes 0.2 s.
A call over a live heap of pointers costs about a fifth of a second of wall time under this quota,
and on 6.8 one call of three paused the program for 101 ms.

## Conclusion

Under 300 millicores the sampling of 10 guarded processes at 100 ms takes 7% to 9% of the quota,
and at 500 ms under 2%.
A used-up quota delays a sample by at most half an interval and stales no guard.
The call to return memory is the costly part under a small quota when the live heap is rich in pointers.
For many processes under a small CPU limit, an interval of 500 ms keeps the cost below 2% of the quota.

## Limits

- One run of each cell on each kernel.
- The probes were alike and idle; a real program's own work shares the quota, and was stood in for by a loop.
- Freshness was polled only in the busy cells.
- The call to return memory was measured three times per heap, in one process.
