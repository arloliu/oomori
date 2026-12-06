# The memory controller enabled under a running guard, run again

- Date: 2026-12-06
- Kind: measurement on a real kernel
- Kernel: 6.8.0-151-generic, Ubuntu 24.04 guest under QEMU with KVM, 2 processors, 4 GiB
- cgroup: v2
- Go: 1.26.8, the probe built without cgo and copied in
- Commit: `b9b9284`, for [plan 024](../plans/024-what-a-user-needs-before-v1.md)

Supersedes [2026-12-06-memory-controller-enabled-under-a-running-guard.md](2026-12-06-memory-controller-enabled-under-a-running-guard.md), of the same day.
That report had the probe's clock starting before `READY`, where it starts as `READY` is printed,
and said the level was read by the second sample, which a probe that looks at the statistics cannot tell.
The part of the guest script was reworked after it: it waits for its own probe and fails with it,
ends a probe that hangs, and tidies up when a step fails.
The limits read and the times of the probe are the same in both.

## Question

A cgroup v2 level whose `cgroup.controllers` does not list `memory` has no memory files.
The guard skips it, asks it for its controllers again at every sample,
and resolves the levels again once it lists `memory`
([design](../design.md#resolving-the-cgroup-directory), rule 6).
That was tested on fixture trees only.

Does a running guard on a real kernel read such a level, and the limit it gets,
once its parent passes the controller down?

## Method

`kerneltest/guest/vm.sh guard controller` runs the part `controller` of `kerneltest/guest/guard.sh`, by root on the node.

- A cgroup `oomori-controller` under the root gets a limit of 384 MiB and holds no process.
  It passes no controller down, so its child `leaf` has no `memory.max`.
- The probe, `kerneltest/probe/guard` in the mode `watch`, is started in `leaf` with an interval of 100 ms.
  It asks the guard's statistics once in an interval and prints a line
  when the state, the total, the tightest term, the number of levels or the last error changes.
- The script waits for the probe's `READY`, which it looks for every 50 ms.
  3 s later it writes `+memory` to `cgroup.subtree_control` of the parent and 320 MiB to `memory.max` of `leaf`,
  and prints when it did, by the guest's time since boot.
- The probe is not moved, and no bound is set.

Two views:

- **host**: the probe sees the cgroup mount of the node, and so the parent and its limit.
- **namespace**: the probe is started under `unshare --cgroup --mount`,
  with the node's cgroup mount taken away and a cgroup mount of the namespace put in its place, as a container has it.
  `leaf` is then the root the probe sees, at `/`, and the parent is not visible.

A view passes when the first line is printed before the change and reads the total expected there,
the next line reads a total of 320 MiB and the process's own level with a limit of 320 MiB,
that line comes no later than 1 s after the change, and every line reads healthy with no error.
1 s is a threshold for this run at 100 ms, not a promise of the guard.

## Result

The part was run five times while the script was written, and the last, at the commit above, is the one below.
In the first the namespace view did not start:
a cgroup mount cannot be put over the node's, which the script now takes away first.
Every other view of the earlier runs read the same limits at the same times of the probe.

| View | Before the change | Change, after `READY` was seen | After the change |
|---|---|---|---|
| host | at 0.1 s: total 402653184, one level, `/oomori-controller` with that limit | at 3.00 s, written in 20 ms | at 3.2 s: total 335544320, levels `/oomori-controller/leaf` with limit 335544320 and `/oomori-controller` |
| namespace | at 0.1 s: total 4106072064, the memory of the machine, no level | at 3.00 s, written in 20 ms | at 3.2 s: total 335544320, one level, `/` with limit 335544320 |

Every line read `state=healthy` and `error=<nil>`, each view printed these two lines and no other,
and each probe ended with a status of 0.
In the namespace view the only cgroup mount was `/ /sys/fs/cgroup ... cgroup2`, and `/proc/self/cgroup` read `0::/`.

The two clocks are not one.
The probe's clock starts as it prints `READY`, and the script looks for `READY` every 50 ms,
so the change fell at about 3.0 to 3.1 s of the probe's clock, and the probe printed the new level about 0.1 to 0.2 s after it.
That is well inside the threshold of 1 s, and no closer than that.

## Conclusion

On 6.8 a running guard read a level that gained the memory controller, and its limit,
about 0.2 s after the change at an interval of 100 ms, with no failed sample seen.
Which sample read it first is not known: the probe looks at the statistics, not at the samples.
It did so from the node's mount, where the level sits under a parent it also reads,
and from the root of a cgroup namespace, where the level is all it sees and the total had been the machine's.

## Limits

- One guest, one kernel, one run of each view as reported, by root on the node; not inside a container an engine made.
- The 5.4 guest runs cgroup v1, where a level has no controller to enable.
- The probe sees the state once in an interval, so a single failed sample between two of its looks can escape it.
- The other rule of the same paragraph of the design was not run:
  a level taken for the real root, which listed `memory` and had no `memory.max`, is looked at again.
  In the namespace view the root the probe saw did not list `memory` before the change, so it was not in that state.
  A level other than the real root is in it only between two steps of a resolution,
  and a run would need the resolver of a running guard held between them.
- A controller taken away again under a running guard was not run.
