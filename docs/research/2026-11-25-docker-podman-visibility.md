# What a Docker or Podman container sees of its memory cgroup

- Date: 2026-11-25
- Kind: measurement on real kernels, with cgroups created by the container engines themselves
- Go: not used; the probe is a shell script

| | cgroup v2 guest | cgroup v1 guest |
|---|---|---|
| Distribution | Ubuntu 24.04 | Ubuntu 20.04 |
| Kernel | 6.8.0-147-generic | 5.4.0-216-generic |
| Docker | 29.1.3 with runc 1.3.4 | 26.1.3 with runc 1.1.12 |
| Podman | 4.9.3 with crun 1.14.1 | not in the archive of the release; not measured |

All packages come from the Ubuntu archive.
The guests are the ones of the two pod reports, so a kubelet and containerd were running beside the engines.

## Question

Does what was measured in Kubernetes pods hold for containers started by Docker and by Podman:
which levels are visible, whether the limit of a parent cgroup can be found,
and whether one rule resolves the cgroup directory in every case?

The rule, from `docs/design.md`:
take the path in `/proc/self/cgroup` relative to the root field of the memory mount, then join it to the mount point.

## Method

`kerneltest/guest/containers.sh` starts one container per case, runs `dump.sh` in it,
and reads the same cgroup from the node with `walk.sh`.
`dump.sh` applies the rule and prints whether the resolved directory exists and which levels it can read from there.

Engines:
Docker with the cgroupfs driver and with the systemd driver,
Podman as root with the cgroupfs manager and with the systemd manager,
and rootless Podman.
What each engine reported about itself matched what was asked for in every run.

Cases, for each engine:

| Case | Arguments |
|---|---|
| limit | `--memory 256m` |
| no limit | none |
| host namespace | `--memory 256m --cgroupns=host` |
| private namespace | `--memory 256m --cgroupns=private` |
| privileged | `--memory 256m --privileged` |
| limited parent | `--cgroup-parent` naming a cgroup limited to 128 MiB, no limit on the container |

The limited parent is a systemd slice with `MemoryMax=` for the systemd driver,
and a directory made by hand for cgroupfs.
The script checks on the node that the parent shows 134217728 before it starts the container; it did in every run.
Rootless Podman was not given a parent.

## Result

29 cases ran on the cgroup v2 guest and 12 on the cgroup v1 guest.
None failed to start, and the rule resolved an existing directory in all 41.

### cgroup v2

"Inside" columns are what the container reads; the last column is every level read from the node, own level first.
The root of the hierarchy has no limit file and is left out.

| Engine | Case | Path in `/proc/self/cgroup` | Levels visible | Limits visible | Limits on the node |
|---|---|---|---|---|---|
| any | limit | `/` | 1 | 268435456 | 268435456, then `max` |
| any | no limit | `/` | 1 | `max` | `max` at every level |
| any | private namespace | `/` | 1 | 268435456 | as for "limit" |
| any | privileged | `/` | 1 | 268435456 | as for "limit" |
| any | host namespace | the path as the node sees it | every level | every level | the same |
| any rootful | limited parent | `/` | 1 | `max` | `max`, 134217728 |

The root field of the mount is `/` in every case.
The engines differ only in where they put the container, which a container in its own namespace cannot see:

| Engine | Path on the node |
|---|---|
| Docker, cgroupfs | `/docker/<id>` |
| Docker, systemd | `/system.slice/docker-<id>.scope` |
| Podman as root, cgroupfs | `/libpod_parent/libpod-<id>` |
| Podman as root, systemd | `/machine.slice/libpod-<id>.scope/container` |
| Podman rootless | `/user.slice/user-<uid>.slice/user@<uid>.service/user.slice/libpod-<id>.scope/container` |

With the systemd manager Podman puts the process one level below the scope, in `container`,
and both levels carry the limit.
For rootless Podman the controllers delegated to the user were `cpu memory pids`, and `--memory` took effect.

### cgroup v1

Docker only.
"none" stands for `9223372036854771712`.

| Case | Path in `/proc/self/cgroup` | Root field of the mount | Own limit | `hierarchical_memory_limit` | Limits on the node |
|---|---|---|---|---|---|
| limit | the path as the node sees it | that same path | 268435456 | 268435456 | 268435456, none, none |
| no limit | the path as the node sees it | that same path | none | none | none at every level |
| host namespace | the path as the node sees it | that same path | 268435456 | 268435456 | as for "limit" |
| private namespace | `/` | `/` | 268435456 | 268435456 | as for "limit" |
| privileged | the path as the node sees it | that same path | 268435456 | 268435456 | as for "limit" |
| limited parent | the path as the node sees it | that same path | none | 134217728 | none, 134217728, none |

One level is visible in every case.
The two drivers gave the same picture; only the path differs, `/docker/<id>` against `/system.slice/docker-<id>.scope`.
Docker warned on every container with a limit that the kernel does not support a swap limit.

## Conclusion

1. The rule holds in all 41 cases, as it did in the pods.
   No root field was found that is not a prefix of the path.
2. On cgroup v2 Docker and Podman give a container its own cgroup namespace by default, privileged or not.
   The container sees one level and its own limit.
   A privileged pod under containerd shares the namespace of the node; a privileged Docker or Podman container does not.
   Which namespace a container gets is the engine's choice, so oomori must not infer it from anything else.
3. With `--cgroupns=host` on cgroup v2 a container sees every level and every limit, like a process on the host.
4. On cgroup v2 the limit of a parent cgroup is not visible from a container in its own namespace.
   A container without a limit under a parent limited to 128 MiB reads `max`.
   This is the case measured for `kubepods.slice`, reproduced without Kubernetes.
5. On cgroup v1 the same container finds 134217728 in `hierarchical_memory_limit`.
6. On cgroup v1 Docker uses the namespace of the host by default;
   `--cgroupns=private` gives a path of `/` and a root field of `/`.
   Either way one level is visible.
7. For a container in its own namespace the cgroup driver changes the path on the node and nothing the container reads.
   In the namespace of the host the number of levels differs too:
   Podman's systemd manager adds the `container` level.
8. systemd's `MemoryMax=` on a slice sets `memory.limit_in_bytes` on the 5.4 guest.

## Limits

- Rootless Docker was not measured.
- Podman on cgroup v1 was not measured: Ubuntu 20.04 does not package it.
  The distributions where that combination is common run other kernels.
- One version of each engine, from one distribution.
- The engines shared the guest with a kubelet and containerd.
- Only the memory limit was set; no memory reservation, swap limit or pod of several containers.
- Nothing was put under memory pressure and nothing was killed.
