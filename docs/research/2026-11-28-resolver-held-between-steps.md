# The resolver held between its steps, on real kernels

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in

## Questions

Three rules of the resolution had been covered by unit tests only
([report](2026-11-26-resolver-under-real-mounts.md), under Limits).

1. When a candidate is moved to another mount point, or unmounted,
   after the walk and before the second read of `mountinfo`,
   does the resolution fail, rather than return no level and leave the host terms alone?
   And when a mount is merely placed over the candidate in that window, what does the resolution return?
2. When a mount is unmounted while the resolver holds a directory on it open, and new mounts are made,
   can a new mount get the mount ID the resolver holds?
3. When the mount ID of an open directory cannot be read, does the resolution fail?

## Method

`kerneltest/guest/vm.sh resolve` runs `resolve.sh` as root on the node,
with oomori's own resolver in `kerneltest/probe/resolve`.
Each scenario runs in a mount namespace of its own, in a cgroup two levels down with a limit on each level,
as in the earlier report.

The probe wraps the process's real source of `/proc` files and holds the resolver before one of its calls
until the script writes a line.
The files, the mounts and the mount IDs the resolver sees stay the kernel's.

- Before the second read of `mountinfo`, the script moves the candidate with `mount --move`,
  unmounts it with `umount -l`, or mounts a tmpfs over its mount point.
  A plain unmount would fail, since the resolver holds directories on the mount.
- After the lazy unmount it makes 50 new tmpfs mounts and looks for the held mount IDs in `mountinfo`.
- Before the first mount ID is read, it mounts a tmpfs over `/proc/<pid>/fdinfo` of the probe.

## Result

The two kernels gave the same answers.
The candidate was mount 769 at `/sys/fs/cgroup` on 6.8 and mount 2969 at `/sys/fs/cgroup/memory` on 5.4.

| Scenario | Resolution |
|---|---|
| candidate moved after the walk | fails: the mount changed in `mountinfo` during the walk; no level |
| candidate unmounted after the walk | fails the same way; no level |
| tmpfs mounted over the candidate after the walk | succeeds with every level through the candidate, reading the real files |
| `fdinfo` hidden before the first mount ID | fails: the mount ID of level `/` cannot be read; no level |

After the lazy unmount and the 50 new mounts, no entry of `mountinfo` had the held ID.

With the tmpfs over the candidate, the entry of the candidate was unchanged, so the second read passed.
The levels and their files were opened relative to the directories the walk had kept, below the new mount,
and every file was on the candidate's mount: the limits read 268435456 and 536870912.

## Conclusion

1. A candidate moved or unmounted during the walk fails the resolution on both kernels,
   and no level is returned in place of the error.
2. A mount ID held by an open directory was not given to a new mount after its mount was unmounted.
3. A mount ID that cannot be read fails the resolution.
4. A mount placed over the candidate after the walk is not seen by that resolution, which reads the real files.
   It is seen at the next resolution, as a mount placed after the levels were resolved.

## Limits

- One guest per kernel, on the node only, with the mounts placed by root.
- The resolver was held at two points: before the second read of `mountinfo`, and before the first mount ID.
  A change at any other point of the walk was not made.
- Fifty new mounts show that the held ID was not reused then, not that it never can be.
- `fdinfo` was hidden by a mount over it, which `ENOENT` reports; another error of that read was not produced.
