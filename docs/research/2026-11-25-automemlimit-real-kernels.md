# automemlimit v0.7.4, v0.7.5 and v1.0.2 on the two target kernels

- Date: 2026-11-25
- Kind: measurement on real kernels; hosts, Docker containers and Kubernetes pods
- Go: 1.26.8, `CGO_ENABLED=0`

| | cgroup v2 guest | cgroup v1 guest |
|---|---|---|
| Distribution | Ubuntu 24.04, systemd 255 | Ubuntu 20.04, systemd 245 |
| Kernel | 6.8.0-147-generic | 5.4.0-216-generic |
| cgroup layout | unified | hybrid: the controllers on v1, plus a cgroup2 mount with no controllers |
| Docker | 29.1.3 | 26.1.3 |
| Kubernetes | v1.31.14 on containerd 2.2.1 | v1.23.17 on containerd 1.7.24 |
| `MemTotal` | 4009848 kB | 4013944 kB |
| `kubepods.slice` limit | 3569213440 | 3573407744 |

Docker used the systemd cgroup driver on both, as `docker info` reported.

Both nodes reserve 512 MiB for the system, so the limit of `kubepods.slice` is below the memory of the machine
([report](2026-11-25-k8s-reserved-memory.md)).

This extends [2026-11-25-automemlimit-versions.md](2026-11-25-automemlimit-versions.md),
which ran four scenarios on a 6.17 host, to the target kernels, to cgroup v1 and to containers.

## Question

Which release finds the limit that actually binds the process, in each way the process can be deployed?
And what is left for oomori's total memory function to add over the newest release?

## Method

`kerneltest/probe/automemlimit/` is one program that prints the result of `memlimit.FromCgroup()`.
It is built three times, once per release, with a separate module file each.
`kerneltest/guest/automemlimit.sh` runs the three binaries in every scenario:

- on the host, as a transient systemd service, with limits set through `MemoryMax=` on the service or on its slice;
- in a Docker container, with the binaries mounted in;
- in the pods of `kerneltest/guest/pods.yaml`, with the binaries copied in.

"Covered" means the process first bind-mounts its own cgroup directory over the cgroup mount point,
in a mount namespace of its own.
The mount point then has two entries in `/proc/self/mountinfo`, and the later one is what the process sees.
The wrapper stops if the mount fails, so a result in that row means the mount was in place.

Every scenario was run twice on each guest, and the two tables were identical.

## Result

"Tightest" is the lowest cgroup limit that applies to the process, as the scenario sets it up.
A cell holds the limit the release returned, or its error.
"not limited" is the error `memory is not limited`.

### cgroup v2, kernel 6.8

| Scenario | Tightest | v0.7.4 | v0.7.5 | v1.0.2 |
|---|---|---|---|---|
| host service, limit 300M | 314572800 | 314572800 | 314572800 | 314572800 |
| host service, no limit, slice limited to 128M | 134217728 | not limited | 134217728 | 134217728 |
| host service, limit 1G, slice limited to 128M | 134217728 | 1073741824 | 134217728 | 134217728 |
| host service, no limit anywhere | none | not limited | not limited | not limited |
| host service, limit 64G, above the memory of the machine | 68719476736 | 68719476736 | 68719476736 | 68719476736 |
| host service, limit 300M, covered | 314572800 | not limited | 314572800 | 314572800 |
| docker, limit 256m | 268435456 | 268435456 | 268435456 | 268435456 |
| docker, no limit | none | not limited | not limited | not limited |
| docker, no limit, parent limited to 128M | 134217728 | not limited | not limited | not limited |
| docker, limit 1g, parent limited to 128M | 134217728 | 1073741824 | 1073741824 | 1073741824 |
| docker, limit 256m, cgroup namespace of the host | 268435456 | 268435456 | 268435456 | 268435456 |
| pod, container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 |
| pod, no limit, bounded by `kubepods.slice` | 3569213440 | not limited | not limited | not limited |
| pod, container without a limit beside a limited one | 3569213440 | not limited | not limited | not limited |
| pod, privileged container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 |

### cgroup v1, kernel 5.4

| Scenario | Tightest | v0.7.4 | v0.7.5 | v1.0.2 |
|---|---|---|---|---|
| host service, limit 300M | 314572800 | 314572800 | 314572800 | 314572800 |
| host service, no limit, slice limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 |
| host service, limit 1G, slice limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 |
| host service, no limit anywhere | none | not limited | not limited | not limited |
| host service, limit 64G, above the memory of the machine | 68719476736 | 68719476736 | 68719476736 | 68719476736 |
| host service, limit 300M, covered | 314572800 | parse error | parse error | 314572800 |
| docker, limit 256m | 268435456 | 268435456 | 268435456 | 268435456 |
| docker, no limit | none | not limited | not limited | not limited |
| docker, no limit, parent limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 |
| docker, limit 1g, parent limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 |
| docker, limit 256m, private cgroup namespace | 268435456 | 268435456 | 268435456 | 268435456 |
| pod, container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 |
| pod, no limit, bounded by `kubepods.slice` | 3573407744 | 3573407744 | 3573407744 | 3573407744 |
| pod, container without a limit beside a limited one | 3573407744 | 3573407744 | 3573407744 | 3573407744 |
| pod, privileged container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 |

The parse error reads
`failed to parse memory.limit_in_bytes value: strconv.ParseUint: parsing "": invalid syntax`.

## Conclusion

1. v0.7.4 is wrong on cgroup v2 whenever the limit that binds is not on the leaf:
   it misses a limit on a slice and returns the leaf's limit when the slice is tighter.
   This agrees with the earlier run on 6.17.
   It also fails on a covered mount, on both cgroup versions.
2. v0.7.5 is right on cgroup v2 in every scenario where the limit can be read.
   On cgroup v1 it still fails on a covered mount.
3. v1.0.2 is right on both kernels in every scenario where the limit can be read.
4. On cgroup v2 no release finds a parent's limit from inside a container in its own namespace,
   and none can: the container cannot read it.
   The four rows are the two containers under a limited parent and the two pods bounded by `kubepods.slice`.
   With a limit of 1g under a parent of 128M all three return 1g, which is eight times too much.
5. On cgroup v1 every release finds an ancestor's limit, in containers and pods as well.
6. No release caps a limit that is above the memory of the machine: all return 64G on a machine with 4 GiB.
7. With no limit, every release returns an error and no number.

What oomori's total memory function would add over `FromCgroup` of v1.0.2, on this evidence:
a number where `FromCgroup` returns an error for no limit, and a cap at the memory of the machine.
It adds no reading that v1.0.2 gets wrong.
Whether `memlimit`'s own fallback already supplies the first of the two was not measured.

## Limits

- `memlimit.FromCgroup()` only.
  The fallback to the memory of the machine that `memlimit` offers was not exercised, nor was `memlimit.Set`.
- One kernel build, one Docker version and one Kubernetes version per cgroup version.
- The covered mount was made by hand with `unshare` and `mount --bind`; no container engine was found to produce one.
- In the pods the probe ran through `kubectl exec`, in the container's cgroup and namespaces.
