# Memory reserved on a Kubernetes node: can a container without a limit tell?

- Date: 2026-11-25
- Kind: measurement on real kernels, with cgroups created by a real kubelet
- Environments: the two guests of
  [2026-11-25-k8s-1.23-pod-visibility.md](2026-11-25-k8s-1.23-pod-visibility.md) (kernel 5.4, cgroup v1, Kubernetes v1.23.17)
  and [2026-11-25-k8s-1.31-pod-visibility.md](2026-11-25-k8s-1.31-pod-visibility.md) (kernel 6.8, cgroup v2, Kubernetes v1.31.14)
- Go: not used

## Question

With the defaults of kubeadm the limit of `kubepods.slice` equals the memory of the machine.
A node that reserves memory for the system sets it lower.
A container without a limit of its own is then bounded by a limit on an ancestor.
Can it find that limit?

## Method

`kerneltest/guest/reserved.sh` adds `systemReserved: memory: 512Mi` to the configuration of the kubelet and restarts it.
It then reads the limit of `kubepods.slice` from the node,
reads the limit files and `/proc/meminfo` inside the container of the pod `besteffort`, which has no limit,
and creates the pod `downward`, which has no limit either
and receives `limits.memory` in an environment variable through the downward API.

The script was run twice, the second time to add the pod `downward`, and the saved output is that of the second run.
The limits of `kubepods.slice` before the change are those printed by the first run,
and they equal the ones in the two reports named above.

## Result

All values in bytes unless a unit is given.

| | cgroup v1, Kubernetes v1.23 | cgroup v2, Kubernetes v1.31 |
|---|---|---|
| `MemTotal` | 4013944 kB = 4110278656 | 4009848 kB = 4106084352 |
| `kubepods.slice` limit before | 4110278656 | 4106084352 |
| `kubepods.slice` limit after | 3573407744 | 3569213440 |
| node allocatable after | 3387256Ki = 3468550144 | 3383160Ki = 3464355840 |
| inside: own limit file | 9223372036854771712 (no limit) | `max` |
| inside: `hierarchical_memory_limit` | 3573407744 | no such line |
| inside: `MemTotal` | 4013944 kB | 4009848 kB |
| inside: `limits.memory` from the downward API | 3468550144 | 3464355840 |

The limit of `kubepods.slice` dropped by 536870912, which is 512 MiB, on both.
The value from the downward API equals the allocatable memory of the node.
It is 104857600 below the limit of `kubepods.slice`, which is 100 MiB.

## Conclusion

1. On cgroup v1 a container without a limit finds the lowered limit in `hierarchical_memory_limit`.
2. On cgroup v2 it finds nothing: its own file reads `max` and `/proc/meminfo` shows the whole machine.
   A total computed from what the container can read is 512 MiB too high here.
3. On both, the kubelet gives a container without a limit the allocatable memory of the node
   when it asks for `limits.memory` through the downward API.
   That value is a little below the limit of `kubepods.slice`, so as a total it is not too high.
   It is shared by every pod on the node: it bounds the total, and says nothing about how much is left.
   It is the only way found so far for a cgroup v2 container to learn of this limit,
   and it needs the pod specification to pass it in.

A later run qualifies conclusion 3: see [2026-11-26-downward-api-after-kubelet-restart.md](2026-11-26-downward-api-after-kubelet-restart.md).

## Limits

- One reservation size and one way of setting it; `kubeReserved` and eviction thresholds were not varied.
- The 100 MiB gap is what these two nodes showed; where it comes from was not examined.
- The variable is fixed when the container is created.
  A later change on the node does not reach a running container.
- Only a container with no limit was read through the downward API.
- Nothing was put under memory pressure,
  so whether the kernel kills at the limit of `kubepods.slice` as expected was not observed.
