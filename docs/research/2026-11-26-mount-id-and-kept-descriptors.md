# Can the mount of an open cgroup file be read, and what does a kept descriptor read?

- Date: 2026-11-26
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-147-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Engine: Docker 26.1.3 on 5.4 and Docker 29.1.3 on 6.8, systemd cgroup driver, image `busybox:1.36`
- Go: 1.26.8, the probe built without cgo and copied in

## Questions

The resolver in the design identifies a cgroup directory by the mount it is on.
It reads the mount ID of an open descriptor from `/proc/self/fdinfo` and compares it with `mountinfo`.

1. Can that ID be read on both target kernels, on the node and inside a container that is not privileged,
   and does it equal the ID in `mountinfo`?
2. Does a descriptor kept open on a cgroup file return new values when the limit, the usage and the statistics change?
3. After a mount is placed over a file of a level, or over the directory of a level,
   what does a kept file descriptor read, what does a new open relative to a kept directory descriptor read,
   and what does a new open by path read?

## Method

`kerneltest/guest/vm.sh mountid` and `vm.sh descriptors` run the probe in `kerneltest/probe/samplecost`.

`mountid` opens every level of the process's path and every file a level is read through,
and prints the `mnt_id` of each descriptor beside the ID of the `mountinfo` entry it should be on.
It runs on the node, and in a Docker container with a limit of 256 MiB and no added privilege.

`descriptors` runs as root on the node.
It makes a cgroup with a limit of 512 MiB, moves the probe into it, and has the probe open the directory and the files and keep them.
Then, with the probe waiting between steps, the script:
lowers the limit to 384 MiB; has the probe write to 64 MiB of new memory;
binds an ordinary file holding `424242` over the limit file, and removes it;
binds a directory of such files over the directory of the cgroup, and removes it.
After each step the probe reads every file three ways and prints the value and the mount ID of the descriptor:
`pread` at offset 0 on the kept descriptor, a new `openat` relative to the kept directory descriptor, and a new open by full path.

## Result

### Mount IDs

| Where | Path in `/proc/self/cgroup` | Mount | Descriptors compared | Result |
|---|---|---|---|---|
| 6.8 node | a session scope three levels down | 33 at `/sys/fs/cgroup`, root `/` | 17 | all equal |
| 6.8 container | `/` | 1794 at `/sys/fs/cgroup`, root `/` | 5 | all equal |
| 5.4 node | a session scope three levels down | 49 at `/sys/fs/cgroup/memory`, root `/` | 20 | all equal |
| 5.4 container | the scope of the container | 2785 at `/sys/fs/cgroup/memory`, root that same path | 5 | all equal |

On the 6.8 node the root level has no `memory.max`; the probe reports it absent, which is the expected absence.
No ID was unreadable.

### Kept descriptors and new values

On both kernels the kept descriptor of the limit file read 536870912 and then 402653184 after the limit was lowered.
After 64 MiB were written:

| Kernel | File | Kept descriptor before | Kept descriptor after | New descriptor |
|---|---|---|---|---|
| 6.8 | `memory.current` | 1 MiB | 65 MiB | 65 MiB |
| 6.8 | `memory.stat`, `anon` | 0 MiB | 65 MiB | 65 MiB |
| 5.4 | `memory.usage_in_bytes` | 1 MiB | 65 MiB | 65 MiB |
| 5.4 | `memory.stat`, `rss` | 0 MiB | 65 MiB | 65 MiB |

### A mount placed afterwards

The real limit was 402653184 and the covering file held 424242.
The results were the same on 5.4 and 6.8.

| Mount placed over | Kept file descriptor, `pread` | New `openat` from the kept directory | New open by path |
|---|---|---|---|
| the limit file | real value, the cgroup mount | 424242, another mount | 424242, another mount |
| the directory of the level | real values, the cgroup mount | real values, the cgroup mount | 424242 for every file, another mount |

With the limit file covered, the other files of the level read the real values all three ways.
The kept directory descriptor reported the cgroup mount throughout.
After each mount was removed, every read returned the real value on the cgroup mount again.

## Conclusion

1. The mount ID of an open cgroup directory and of an open cgroup file can be read from `/proc/self/fdinfo` on 5.4 and on 6.8,
   on the node and in a container that is not privileged, and it equals the ID in `mountinfo`.
   This holds where the root field of the mount is `/` and where it is the container's own path.
2. A kept descriptor of the limit file, the usage file and `memory.stat` returns the current value on each `pread`,
   on cgroup v1 and v2.
3. A kept file descriptor is not affected by a mount placed over its name or over its directory.
   A file opened anew relative to a kept directory descriptor is taken by a mount over that file,
   and is not taken by a mount over the directory.
   Wherever a read returned the covering file, the mount ID of that descriptor was not the ID of the cgroup mount.

## Limits

- One guest per kernel, one container engine, and the systemd cgroup driver only.
  A Kubernetes pod and Podman were not run; the earlier reports found their mounts to have the same shape.
- The statistic followed in `memory.stat` was anonymous memory.
  `inactive_file`, which the working set uses, was not exercised.
- The mounts were placed in the mount namespace of the node, by root.
  A mount placed inside a container's namespace was not tried.
- The covering mounts were bind mounts of a file and of a directory.
  A mount moved over another, and a mount on a directory between the mount point and the level, were not tried;
  plan 002 tests them with the resolver itself.
- A cgroup removed or renamed under a kept descriptor was not tried.
