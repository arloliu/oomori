# A cgroup replaced under an unchanged path

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in

Superseded in part: the guard now checks on cgroup v1 that its own level still holds the process, and follows the new cgroup, as [2026-11-28-guard-follows-a-renamed-cgroup.md](2026-11-28-guard-follows-a-renamed-cgroup.md) measures.

## Questions

A guard reads `/proc/self/cgroup` on every sample and resolves the levels again only when the path changes
or a file can no longer be read.
The design names a cgroup replaced under the same path as a blind spot.

1. Does cgroup v1 let a cgroup directory be renamed, so that a new one can be made under the old name
   and the process moved into it?
   Does cgroup v2?
2. After that, and after a cgroup is removed and made again, what do the descriptors of the old cgroup read:
   a file descriptor kept open, a file opened anew relative to the kept directory descriptor, and a file opened by path?

## Method

`kerneltest/guest/vm.sh descriptors` runs the `hold` mode of `kerneltest/probe/samplecost` as root on the node,
in a cgroup with a limit, as in the [earlier report](2026-11-26-mount-id-and-kept-descriptors.md).
The probe takes the descriptors of its own level at the start and keeps them.
After the steps of that report, `samplecost.sh` adds two:

- Renamed: the directory is renamed with `mv`, a new cgroup is made under the old name with a limit of 320 MiB,
  and the probe is moved into it.
  The old cgroup had a limit of 384 MiB and holds the 64 MiB the probe wrote.
- Remade: the old cgroup is removed.
  Where the rename is refused, the probe is moved to the root, the cgroup is removed and made again with 320 MiB,
  and the probe is moved back.

The kept descriptors are the ones taken at the start throughout.
After the rename, removing the renamed cgroup leaves them in the same state as a cgroup removed and made again:
on a removed cgroup, with the process in a new one under the old path.

## Result

On 6.8 the rename was refused: `mv` reported `Operation not permitted`.
On 5.4 it succeeded, and `/proc/<pid>/cgroup` showed the same path before and after.

| Kernel, case | Kept file descriptor | New `openat` from the kept directory | New open by path |
|---|---|---|---|
| 5.4, renamed | the old cgroup: limit 384 MiB, usage 65 MiB | the old cgroup, the same values | the new cgroup: limit 320 MiB, usage 0.1 MiB |
| 5.4, old cgroup removed | `ENODEV` | `ENOENT` | the new cgroup |
| 6.8, removed and made again | `ENODEV` | `ENOENT` | the new cgroup |

Every descriptor and every new open was on the cgroup mount throughout.
The kept directory descriptor of a removed cgroup still reported that mount.

## Conclusion

1. cgroup v1 on 5.4 lets a cgroup directory be renamed; cgroup v2 on 6.8 does not.
2. On cgroup v1, after a rename, a new cgroup under the old name and a move of the process into it,
   a guard reads the old cgroup through what it keeps,
   whether it keeps its files open or reopens them from the kept directory,
   and the path it reads does not change.
   Nothing it reads tells it that the cgroup was replaced.
3. A removed cgroup cannot be read through what was kept:
   a kept file gives `ENODEV`, and a file opened from the kept directory gives `ENOENT`.
   A guard that finds a file it can no longer read resolves the levels again, which reaches the new cgroup by path.

## Limits

- One guest per kernel, on the node only, by root.
  The rename was not tried from inside a container.
- On 5.4 the removed case was reached through the rename, not by moving the process out and removing the cgroup.
  The kept descriptors were on a removed cgroup either way.
- Whether any tool or runtime renames cgroups in practice was not looked at.
