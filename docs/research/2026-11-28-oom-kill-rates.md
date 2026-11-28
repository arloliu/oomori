# Kill rates with and without the guard

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest;
  both under QEMU with KVM, 4 GiB, 2 processors, no swap
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8; Docker 26.1.3 on 5.4 and 29.1.3 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: `9924f3f` and `94e9cb8` before the guard returned free memory by default; `f39e429` after

Superseded in part: two processes on 6.8 were killed in 1 of 20 runs when run again, as [2026-11-28-sweep-steady-and-spare-memory.md](2026-11-28-sweep-steady-and-spare-memory.md) reports.

## Questions

Plan 004 asks how much the guard lowers the rate of out-of-memory kills:

1. In a burst that does not fit its cgroup, with the limit on the process's own level.
2. With a tighter parent: on the host, where every level is visible,
   and in a container, where only its own level is; beside a sibling that uses memory.
3. With the page cache filling the cgroup before an allocation.
4. With two processes, each with its own guard, in one cgroup.
5. How fast the guard follows a lowered limit, and a move of the process to another cgroup.

## Method

`kerneltest/guest/vm.sh oom PART...` runs `kerneltest/guest/oom.sh` as root in the guest,
which starts `kerneltest/probe/oom` in a new systemd scope, or a Docker container, for every run.
A run counts as killed when the kernel's `oom_kill` counter in `/proc/vmstat` rose during it;
the guest runs nothing else the kernel could kill.

The burst: 8 goroutines each allocate a buffer of between half and all of an eighth of the limit, write every page,
hold it 100 ms and drop it, for 5 s; at once they ask for about three quarters of the limit.
With the guard, each buffer is first reserved with `TryReserve`, released once written,
and a rejected request is not allocated; the worker waits 10 ms before its next one.
`GOMEMLIMIT` is unset.

- Burst: scopes of 256 MiB and 512 MiB, 50 runs each.
- Parent: a slice of 256 MiB; on the host a scope in it with no limit or 1 GiB;
  then a container under the slice with no limit or 1 GiB, beside a sibling container that holds 96 MiB,
  and with `OOMORI_MEMORY_LIMIT=256Mi`; 20 runs each.
- Page cache: 256 MiB written and read inside a scope of 256 MiB, then one request of 96 to 192 MiB; 20 runs.
- Two processes: two probes in one scope of 256 MiB, 4 goroutines each; 20 runs.
- Change: the guard in a scope of 512 MiB; after 2 s the limit becomes 384 MiB,
  or the process moves to a cgroup of 320 MiB; the probe polls the guard's total every 5 ms; 20 runs each.

The parts ran twice:
first with the guard as it was,
then after it began to return free memory to the system by default when the room runs short.

## Result

### Kills

| Case | Without the guard | With the guard, before | With the guard, after |
|---|---|---|---|
| burst, 256 MiB and 512 MiB, both kernels | 400 of 400 | 0 of 400 | 0 of 400 |
| parent on the host, scope unlimited or 1 GiB, both kernels | 160 of 160 | 0 of 160 | 0 of 160 |
| container under the parent, 6.8 | 40 of 40 | 40 of 40 | 40 of 40 |
| container under the parent, 5.4 | 40 of 40 | 0 of 40 | 0 of 40 |
| container beside the sibling, both kernels | 40 of 40 | 40 of 40 | 40 of 40 |
| container with `OOMORI_MEMORY_LIMIT`, both kernels | 40 of 40 | 0 of 40 | 0 of 40 |
| page cache, both kernels | 0 of 40 | 0 of 40, no rejection | |
| two processes, 6.8 | 20 of 20 | 0 of 20 | 0 of 20 |
| two processes, 5.4 | 20 of 20 | 0 of 20 | 12 of 20 |

In a container on cgroup v2 the guard sees only the container's own level, so the slice's limit is not in its total.
On cgroup v1 the container's level reports `hierarchical_memory_limit`, which carries the slice's limit,
so the guard used it although it cannot see the slice's level.
Neither version shows the sibling's usage.

### What the guard let through

| Kernel, case | Before: admitted in 5 s, MiB/s | After: admitted in 5 s, MiB/s |
|---|---|---|
| 6.8, burst 256 MiB | 8.3, 39 | 40.8, 193 |
| 6.8, burst 512 MiB | 8.3, 79 | 40.5, 385 |
| 5.4, burst 256 MiB | 8.3, 39 | 40.7, 193 |
| 5.4, burst 512 MiB | 8.3, 78 | 40.8, 386 |
| 6.8, two processes, the two together | 4.2, 20 | 21.5, 100 |
| 5.4, two processes, the two together | 4.2, 20 | 30.4, 153 |

Before the change the guard admitted the first buffers of a run and almost nothing after.
A rejection printed with the Go runtime's readings showed why:
the heap held about 198 MB of objects, the live heap of the only collection of the run was 146 MB,
and the room under the limit was used.
With `GOMEMLIMIT` unset the runtime collects when the heap reaches twice the live heap, about 292 MB, above the limit;
with `GOMEMLIMIT` at 75% or 90% of the limit it collects near that limit, which is above the budget the guard admits to.
The guard stops admitting first, so the dropped buffers are never collected.
Calling `debug.FreeOSMemory` after a rejection, at most once a second, raised the admissions to 44 in a local run,
and at most every 200 ms to 178, with no kill.

### Two processes on 5.4

After the change, 12 of 20 runs on 5.4 were killed: in 5 one probe, in 4 the other, in 3 both.
A call that returns free memory lowers the usage both guards read,
and each then admits against the same room, which neither one's reservations count for the other.
On 6.8 none of the 20 was killed.
Why the two kernels differ was not looked at.

### Changes

| Kernel | Limit lowered: mean, most | Process moved: mean, most |
|---|---|---|
| 6.8 | 56 ms, 103 ms | 55 ms, 104 ms |
| 5.4 | 66 ms, 106 ms | 57 ms, 105 ms |

Every one of the 80 runs saw the new total, each within about one interval of 100 ms.

## Conclusion

1. Without the guard every burst run was killed; with it none was, before or after the change, on both kernels.
2. A tighter parent on the host is used, and no guarded run was killed.
   In a container the parent's limit is a blind spot on cgroup v2, killing every guarded run,
   and a sibling's usage is one on both versions.
   `OOMORI_MEMORY_LIMIT` closes the first.
3. Page cache caused no rejection and no kill.
4. Two guarded processes in one cgroup were never killed before the change, when the guard barely admitted,
   and were killed in 12 of 20 runs on 5.4 after it.
   This fails the gate of at most 5%.
5. A lowered limit and a move are followed within about one interval, inside the gate of three.
6. Before the change the guard starved `TryReserve` once dropped buffers filled the budget;
   after it the burst was admitted about five times as often.

## Limits

- One guest per kernel; 50 runs for the burst, 20 for the other parts.
- One workload shape; the guard's throughput depends on how fast the program drops its buffers.
- The cause of the difference between the kernels with two processes was not looked at.
- The page-cache part made one request; repeated requests after the cache filled were not run.
