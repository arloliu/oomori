# Does a pod get the new allocatable memory straight after the kubelet's reservation changed?

- Date: 2026-11-26
- Kind: measurement on a real kernel, one occurrence
- Kernel: 5.4.0-216-generic, Ubuntu 20.04 guest under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout
- Kubernetes: v1.23.17 from kubeadm, containerd 1.7.24, systemd cgroup driver
- Go: not used

## Question

[The reserved-memory report](2026-11-25-k8s-reserved-memory.md) found what a container without a limit receives
when it asks for `limits.memory` through the downward API: the allocatable memory of the node.
Its output came from a second run of the script.
Is the value right for a pod created straight after the kubelet restarted with a new reservation?

## Method

`kerneltest/guest/reserved.sh` on a newly installed node.
It adds a reservation of 512 MiB to the kubelet's configuration, restarts the kubelet,
waits for the limit of `kubepods.slice` to change, and creates the pod `downward` again.

Three runs:

1. The script as it was, on the new node.
2. The script as it was, again, with the reservation already in place and no restart.
3. After the reservation was removed and the kubelet restarted:
   the script changed to wait, after its restart, until the kubelet serves `exec`,
   and to create the pod twice, at once and 30 s later.

## Result

`MemTotal` is 4013944 kB.
The node reported `allocatable=3387256Ki`, which is 3468550144, before the pod was created in every run.

| Run | `kubepods.slice` limit before and after | `MEMORY_LIMIT` in the container |
|---|---|---|
| 1 | 4110278656, 3573407744 | 4005421056 |
| 2 | 3573407744, 3573407744 | 3468550144 |
| 3, pod created at once | 4110278656, 3573407744 | 3468550144 |
| 3, pod created 30 s later | | 3468550144 |

4005421056 is `MemTotal` less 100 MiB: the allocatable memory from before the reservation.

## Conclusion

In run 1 the container was handed the allocatable memory from before the change,
although the node object already showed the new value and the limit of `kubepods.slice` had already fallen.
The value was 512 MiB too high, and it stays in the container's environment for as long as the container lives.

It happened once in two runs that restarted the kubelet.
The run where it did not happen had waited for the kubelet to serve `exec` first.

For oomori this means that a bound taken from the downward API can be too high,
when the pod was created just after the node's reservation changed.

## Limits

- One occurrence, on one kernel and one Kubernetes release; the 6.8 guest with v1.31 gave the right value on its first run.
- Why the kubelet handed out the old value was not looked into.
- How long after a restart the old value can still be handed out was not measured.
- A pod with a limit of its own was not read; it should not depend on the allocatable memory at all.
