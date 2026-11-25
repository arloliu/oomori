# Does memory.pressure of a container rise under a parent's limit?

- Date: 2026-11-25
- Kind: measurement on a real kernel
- Kernel: 6.8.0-147-generic, Ubuntu 24.04 guest under QEMU with KVM, 4 GiB, no swap
- cgroup: v2
- Engine: Docker 29.1.3 with runc 1.3.4, systemd cgroup driver
- Go: not used

## Question

On cgroup v2 a container in its own cgroup namespace cannot read a limit set on an ancestor
([Docker and Podman](2026-11-25-docker-podman-visibility.md), [Kubernetes](2026-11-25-k8s-1.31-pod-visibility.md)).
`memory.pressure` is readable at its own level.
Does it rise when the ancestor's limit, not a limit of its own, forces the kernel to reclaim?

## Method

`kerneltest/guest/pressure.sh` runs one workload in two containers, neither with a limit of its own:
one under a systemd slice limited to 128 MiB, one with no limit on any ancestor.

The workload writes 90 MiB to shared memory, which cannot be reclaimed without swap,
then writes a 400 MiB file and reads it back, which fills the page cache.
It prints `memory.max`, `memory.current`, `memory.pressure` and `memory.events` of the container at three points.
The script also reads `memory.events` of the slice from the node before and after.

## Result

Under the slice limited to 128 MiB (134217728):

| Point | `memory.max` | `memory.current` | `some` total | `full` total | `memory.events` `max` |
|---|---|---|---|---|---|
| at start | `max` | 1536000 | 0 | 0 | 0 |
| after 90 MiB of shared memory | `max` | 95670272 | 0 | 0 | 0 |
| after the 400 MiB file | `max` | 133959680 | 30069 | 30069 | 0 |

The totals are in microseconds.
All three averages, over 10, 60 and 300 seconds, read 0.00 at every point.
The slice's own `memory.events` went from `max 0` to `max 3043`, with `oom 0` and `oom_kill 0`.

With no limit on any ancestor:

| Point | `memory.max` | `memory.current` | `some` total | `full` total | `memory.events` `max` |
|---|---|---|---|---|---|
| at start | `max` | 1380352 | 0 | 0 | 0 |
| after 90 MiB of shared memory | `max` | 95895552 | 0 | 0 | 0 |
| after the 400 MiB file | `max` | 527761408 | 0 | 0 | 0 |

## Conclusion

1. The pressure totals of the container rise when its parent's limit causes the reclaim,
   and stay at zero without that limit.
   It is a signal of a limit the container cannot read.
2. The signal is small here: 30 ms of stall over a workload that hit the parent's limit 3043 times.
   The averages did not move, so a reader has to watch the totals.
3. The container's own `memory.events` does not move: the `max` events are counted on the slice, which it cannot see.
4. `memory.current` of the container stopped just below the parent's limit.
   A usage that stops growing while the workload goes on is a second sign, though not one that gives the limit in advance.

## Limits

- One run, one workload, one kernel.
- The memory that was reclaimed was page cache, which is cheap to drop.
  A process that grows anonymous memory towards the parent's limit, with no swap, was not tried:
  whether pressure rises early enough there to act on before the kernel kills is unknown.
- cgroup v1 has no `memory.pressure` per cgroup, and there the ancestor's limit can be read anyway.
- Docker only; a Kubernetes pod under `kubepods.slice` was not tried.
