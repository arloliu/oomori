# The cgroup mounts of a running process, observed for an hour

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Runtimes: Docker 26.1.3 and Kubernetes v1.23.17 on 5.4;
  Docker 29.1.3, Podman 4.9.3 and Kubernetes v1.31.14 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in

Superseded in part: the resolver now leaves the options of cgroup v2 out of its second read of `mountinfo`, so their change fails no resolution, as [2026-11-28-cgroup2-options-during-the-walk.md](2026-11-28-cgroup2-options-during-the-walk.md) measures.

## Question

A guard checks the mounts when it resolves the levels,
and not again while the path in `/proc/self/cgroup` stays the same.
That is provisional, and plan 003 asks whether the mounts a guard depends on change while a process runs,
under a stated set of operations.

## Method

`kerneltest/guest/vm.sh observe start` runs the `observe` mode of `kerneltest/probe/samplecost`
for an hour in each environment of plan 001:
on the node in a systemd scope, in a Docker container, in a Podman pod on cgroup v2, and in a Kubernetes pod.
Each container has a limit; each has a second container beside it, of the same Docker project or the same pod.
The node's observer runs in a mount namespace of its own, a slave of the node's,
so the node's mounts still reach it and the control mounts placed in it reach nothing else.

The observer resolves the levels with the probe's resolver and keeps the descriptors.
Every 100 ms it reads `mountinfo` and compares every entry whose mount point is a cgroup mount point or below one,
of any filesystem type, with the entries at the start, the super options included;
and it opens every directory and file of the levels again by path
and compares the mount ID, device and inode with those of the descriptor kept from the start.
It prints each change, and a summary with the number of samples, of samples that differed,
of episodes of difference, and of gaps of two intervals or more.

A driver in the guest, `kerneltest/guest/observe.sh`, does the rest:

- Controls, 30 s after the start and 60 s before the end.
  In each environment, from the node into the observer's mount namespace with `nsenter`,
  a file bound over the leaf's limit file and then a tmpfs over the cgroup mount point,
  each for 0.5 s and then each for 0.05 s, half an interval.
- Operations, every 5 minutes from 90 s on, 12 rounds:
  `exec` into each container; a change of each limit, alternating between 256 MiB and 320 MiB;
  a restart of each second container; and `systemctl daemon-reload` on the node.
  The limits were changed with `docker update`, `podman update` and `systemctl set-property` on the scope.
  The kubelets of these releases cannot change the limit of a running container,
  so the driver wrote the pod container's limit file from the node, as a kubelet would.
  The pod's second container was stopped with `crictl` and restarted by the kubelet.

Pass: every 0.5 s control is recorded, and nothing else in the hour differs from the start.

## Result

Every environment took 36000 samples, none late; the widest gap between two samples was 100.2 ms.
The 12 rounds of operations completed on both kernels,
except that in rounds 8 and 10 on each the pod's second container had no running instance when the round came,
so it was not stopped.

| Kernel | Environment | Entries of `mountinfo` compared | Directories and files reopened | Episodes | 0.05 s controls recorded |
|---|---|---|---|---|---|
| 5.4 | node | 13 | 15 | 7 | 3 of 4 |
| 5.4 | Docker | 12 | 5 | 6 | 2 of 4 |
| 5.4 | pod | 12 | 5 | 7 | 3 of 4 |
| 6.8 | node | 1 | 11 | 6 | 2 of 4 |
| 6.8 | Docker | 1 | 5 | 6 | 2 of 4 |
| 6.8 | Podman | 1 | 5 | 6 | 2 of 4 |
| 6.8 | pod | 1 | 5 | 6 | 2 of 4 |

Every episode fell in a control window, and every 0.5 s control was recorded.
A file bound over the limit file showed as a new entry of `mountinfo`
and as the limit file opened by path on another mount, device and inode.
A tmpfs over the mount point showed as a new entry,
and as every file of the levels failing to open by path with `ENOENT`.
Outside the controls, in any environment,
no entry of `mountinfo` and no directory or file of the levels differed from the start.

### The super options of cgroup v2

In a shorter run on 6.8 before the hour,
the entry of the cgroup2 mount changed in every observer about 1.1 s after the start, as the Podman pod started:
its super options went from `rw,nsdelegate,memory_recursiveprot` to `rw`,
and stayed so.
The super options belong to the superblock, which every cgroup2 mount on the machine shares,
and a mount of cgroup2 from the initial user namespace applies its own options to it.
The probe of the [resolver report](2026-11-28-resolver-held-between-steps.md) mounts cgroup2 without those options,
and `podman run --cgroupns=host` was seen to clear them as well.
The trigger in that run was not reproduced: the options were restored with a remount before the hour,
and the Podman pod started then did not clear them; they stayed the same all hour.

oomori compares the super options in its second read of `mountinfo`.
By its code (read; not produced on a kernel), a change of them between the two reads fails that resolution,
and the next one passes.
Between resolutions `mountinfo` is not read, so a change then has no effect on samples.

## Conclusion

1. Under these operations, at 100 ms, over an hour, on 5.4 and 6.8,
   no change was observed in the cgroup mounts or in the directories and files of the levels,
   in any of the environments measured.
2. The observer records a mount that stays 0.5 s; one that stays half an interval it records about half the time.
3. The super options of the cgroup2 superblock can change while a process runs, machine-wide,
   when something mounts cgroup2 from the initial user namespace with other options.
   It was seen once at a Podman start, with its cause not reproduced;
   a cgroup2 mount and `--cgroupns=host` cause it at will.
   For oomori, by its code, it fails at most the one resolution that straddles the change.

## Limits

- One guest per kernel, one hour each, with the operations listed and no others:
  no process was moved, no cgroup was removed, no node was drained, and nothing ran under load.
- The pod's limit was written from the node, not by a kubelet.
- The 0.05 s controls show that a change shorter than an interval can be missed;
  any such change in the hour would have been missed in the same way.
- Rootless Docker, a kubelet on Docker and Podman on cgroup v1 were not run, as in plan 001.
