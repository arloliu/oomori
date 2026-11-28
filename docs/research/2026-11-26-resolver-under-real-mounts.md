# What does the resolver find under real mounts?

- Date: 2026-11-26
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-147-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Engine: Docker 26.1.3 on 5.4 and Docker 29.1.3 on 6.8, systemd cgroup driver, image `busybox:1.36`
- Go: 1.26.8, the probe built without cgo and copied in

Superseded in part: the three rules left to unit tests under Limits are measured in [2026-11-28-resolver-held-between-steps.md](2026-11-28-resolver-held-between-steps.md).

## Questions

The resolver in the design finds the cgroup levels a process can see and identifies each directory by the mount it is on.
Until now it was tested only against directory trees with stated mount IDs.
The rules of the design for a covered mount, a mount moved over another, a mount on the way,
a bind mount over one file, a link back onto the candidate, two candidates that each show part of the path,
and a cgroup v2 level without the memory controller had not been measured.

1. Does the library's own resolver, under real mounts on both target kernels, find the levels and the mounts the design says it finds?
2. Does the total the library returns follow from those levels as the design says:
   the limit of the leaf, the limit of the parent, the memory of the machine, or an error?
3. Does the refusal to follow a symbolic link matter, that is, does a case exist that fails when the refusal is removed?
4. What does the text of `/proc/<pid>/fdinfo` for a cgroup directory look like on the two kernels?

## Method

`kerneltest/guest/vm.sh resolve` builds `kerneltest/probe/resolve`, pushes it to the guest, and runs `kerneltest/guest/resolve.sh` as root.
The probe calls the resolver in `internal/cgroup`, prints each visible level with the mount ID, mount point and root field it came through,
prints what each level reads, and then prints the results of `TotalMemory` and `AvailableMemory`.

The script makes a cgroup with a limit of 512 MiB (536870912) and a child, the leaf, with 256 MiB (268435456).
On cgroup v2 it also makes a second parent with a limit of 536870912 whose child has no memory controller.
Each scenario runs in a mount namespace of its own, as root on the node, with the probe as a member of the leaf.
A planted or covering file always holds 424242, which no real limit can be, so a check can tell that it was read.
Each scenario has controls that show the mounts are in place, for example that a read by path gives the covering file.
A check is a line that has to match, or must not match, a line of the probe's output; it prints `OK` or `FAIL`.

The scenarios:

- a container without privileges, with a limit of 256 MiB, as the baseline in a container
- on the node, no mount changed
- a cgroup v2 level without the memory controller (6.8 only)
- the leaf covered by a tmpfs
- the leaf covered by a second mount of the hierarchy
- the mount point of the hierarchy covered by a tmpfs
- a bind mount of the parent moved over the mount point of the hierarchy
- a tmpfs on the way to the leaf, with a planted leaf in it
- a bind mount over one file of the leaf, for each file a level is read through, alone and with a second mount that shows the level intact
- a symbolic link in place of a mount point, leading back onto that mount
- two mounts that each show part of the path

The script also prints the text of `/proc/self/mountinfo`, `/proc/self/cgroup` and the fdinfo of a cgroup directory and file,
on the node and in a container, for use as parser fixtures.

## Result

Every check passed: 89 lines start with `OK ` on 6.8 and 85 on 5.4, and no line contains `FAIL`.
The output ends with `every check passed` on both kernels.
A repeat on each guest, after the script was made to fail on a probe that stops early, gave the same check lines.

Mount IDs differ between the namespace of the node and the namespace of a scenario, because a new mount namespace gets new IDs.
So the table names mounts by role.
"The mount of the node" is the mount of the hierarchy at `/sys/fs/cgroup` on 6.8 and at `/sys/fs/cgroup/memory` on 5.4, with root `/`.

### All scenarios

"Leaf" is the cgroup the probe was a member of, "parent" the one above it, and "root" the root of the hierarchy.
On 6.8 the root level is visible but has no memory files (`memory=false`); on 5.4 it has them and no limit.
"Total" is what `TotalMemory` returned; "machine" is 4106092544 on 6.8 and 4110274560 on 5.4, from `/proc/meminfo`.

| Scenario | Levels visible, 6.8 | Levels visible, 5.4 | Total, 6.8 | Total, 5.4 |
|---|---|---|---|---|
| Container, 256 MiB, no privilege | one level, `/`, through the mount of the container | one level, the scope of the container, through the mount of the container, whose root field is that path | 268435456, the limit of the container | 268435456, the limit of the container |
| Node, no mount changed | leaf, parent and root, all through the mount of the node | leaf, parent and root, all through the mount of the node | 268435456, the limit of the leaf | 268435456, the limit of the leaf |
| Level without the memory controller | leaf with no memory files, parent with them, root; all through the mount of the node; nothing is read at the leaf | not run | 536870912, the limit of the parent | not run |
| Leaf covered by a tmpfs | parent and root through the mount of the node; the leaf is not a level | the same | 536870912, the limit of the parent | 536870912, the limit of the parent |
| Leaf covered by a second mount of the hierarchy | leaf through the covering mount; parent and root through the mount of the node | the same | 268435456, the limit of the leaf | 268435456, the limit of the leaf |
| Mount point of the hierarchy covered by a tmpfs | none; the resolution has 0 levels and no error | none; the same | 4106092544, the machine | 4110274560, the machine |
| Mount of the parent moved over the mount point | leaf and parent through the moved mount, whose root field is the path of the parent; the root is not a level | the same | 268435456, the limit of the leaf | 268435456, the limit of the leaf |
| Tmpfs on the way, with a planted leaf | the root only, through the mount of the node | the same | 4106092544, the machine | 4110274560, the machine |
| Bind mount over one file, alone | none; the resolution fails | none; the resolution fails | error | error |
| Bind mount over one file, with a second mount | leaf through the second mount; parent and root through the mount of the node | the same | 268435456, the limit of the leaf | 268435456, the limit of the leaf |
| Symbolic link in place of a mount point | parent and root through the mount of the node; the leaf is not a level | the same | 536870912, the limit of the parent | 536870912, the limit of the parent |
| Two mounts that each show part of the path | leaf through a mount whose root field is the path of the leaf; parent and root through the mount of the node | the same | 268435456, the limit of the leaf | 268435456, the limit of the leaf |

In the container, the two kernels differ in the shape of the mount as the earlier reports found:
on 6.8 the root field is `/` and the path in `/proc/self/cgroup` is `/`, on 5.4 both name the scope of the container.
On 5.4 the container also printed a warning about swap limit capabilities from Docker; it is not part of the probe's output.

In the scenarios where the leaf is missing from the visible levels, the leaf's limit is never reported as the total;
the next level up supplies the total, or the memory of the machine when no level is left.
In the scenarios with a covering file, no line of the output contains 424242.

`AvailableMemory` returned no error in every scenario except the bind mount over one file without a second mount, where it returned the same error as `TotalMemory`.
Its value was not checked.

The error of the bind mount over one file, the same on both kernels and for `TotalMemory` and `AvailableMemory` alike:

```
level /oomori-resolve/leaf: a mount shows the level, and none shows all of its files on that mount
```

### A bind mount over one file

The files of the leaf that a level is read through, and each was covered in turn by a bind mount of an ordinary file:

- 6.8: `cgroup.controllers`, `memory.max`, `memory.current`, `memory.stat`
- 5.4: `memory.limit_in_bytes`, `memory.usage_in_bytes`, `memory.stat`, `memory.use_hierarchy`

For each file on each kernel, with that one mount alone, the resolution failed with the error above, and so did both public functions.
For each file, when a second mount of the hierarchy that shows the level intact was added, the leaf came through the second mount,
the parent through the mount of the node, the leaf read its limit, and the total was the limit of the leaf.
That is 4 files times 2 cases on each kernel, with the covering file never read.

### A symbolic link back onto a mount

A cgroup file system refuses a symbolic link, so a link cannot stand for a component below a mount point.
The `ln` error is in the output on both kernels: `Operation not permitted`.

The case was built another way.
A second mount of the hierarchy was made, and a descriptor kept open on its root.
The leaf was covered on the mount of the node by a tmpfs, so only the second mount could show it.
The parent directory of the second mount's mount point was covered by a tmpfs,
and a symbolic link to `/proc/<pid>/fd/<n>` of the kept descriptor was put where the mount point had been.
The controls show that `mountinfo` still names the second mount at that point,
that the descriptor the link leads to is on the second mount,
and that a read that follows the link gives the real limit of the leaf.

The resolver did not follow the link: the leaf was not a level, the parent came through the mount of the node,
and the total was the limit of the parent, 536870912, on both kernels.

Control run: the probe was rebuilt once with `O_NOFOLLOW` removed from the flags of the directory opens, and run in both guests.
Exactly two checks fail on each kernel, both in this scenario:
the leaf is then a level, found through the second mount at the point of the link, and the total is the limit of the leaf, 268435456, not that of the parent.
The output has 87 `OK ` lines on 6.8 and 83 on 5.4; every other check still passes.
So the scenario does exercise the refusal to follow a link.
The library source was restored afterwards and is unchanged.

### The fdinfo text

The fdinfo of a cgroup directory, and of a file in it, has three lines on 5.4: `pos`, `flags` and `mnt_id`.
On 6.8 it has four: the same three and `ino`.
`flags` is `0100000` on both.
The output holds it for the node and for a container, beside the whole of `/proc/self/mountinfo` of each;
these became parser fixtures under `internal/cgroup/testdata/linux-5.4/` and `linux-6.8/`
(`fdinfo.node`, `fdinfo.docker`, `mountinfo.whole.node`, `mountinfo.whole.docker`).
The `mnt_id` of the descriptors in the fixture section is another number than the mount of the baseline scenario, as the namespaces differ.

## Conclusion

1. On 5.4 and on 6.8 the resolver identifies each level by the mount of its open directory,
   and in every scenario the mount it reported for a level is the one that role says:
   the mount of the node, the covering mount, the moved mount, the second mount, or the mount that shows only the leaf.
2. A covered mount, a mount moved over another, a mount on the way down, a bind mount over one file of a level,
   a link back onto the candidate, and two candidates that each show part of the path behaved as the design says on both kernels.
3. A level hidden by another mount was not read through the covering mount.
   The covering tmpfs, the planted leaf and the covering files were never read; no output line contains 424242.
4. When the mount point of the hierarchy is covered, or a mount sits on the way to the leaf,
   the library reports the memory of the machine, or the limit of the level that is still visible,
   and not an error and not a value read from the covering mount.
5. A bind mount over any one file of a level, for each file the level is read through, makes the resolution fail with an error
   when no other mount supplies the level, and the level is supplied by a second mount when one shows it intact.
   The failed level is not dropped and the total does not fall back to the host terms.
6. A moved mount over the mount point is read through its own root field: leaf and parent came through it, and the root, whose mount lies underneath, did not.
7. A cgroup v2 level without the memory controller is visible with no memory files, nothing is read at it, and the total comes from its parent.
   This was run on 6.8 only.
8. The refusal to follow a symbolic link is needed for the case where a link leads back onto a mount:
   with it removed, two checks fail on each kernel and the leaf's limit is reported as the total.
9. The fdinfo text of a cgroup directory has three lines on 5.4 and four on 6.8, and the parser fixtures hold both.

## Limits

- One guest per kernel, one container engine, and the systemd cgroup driver only.
- The mounts were placed by root in a mount namespace of the node, not inside a container's namespace.
  The container run was the baseline only, with no mount changed.
- No mount was placed while the resolver was walking.
  The second read of `mountinfo`, and the pinning of a mount by an open directory, were not exercised on a real kernel.
- A mount ID that cannot be read was not produced, so the resolution failing on it was not exercised.
- cgroup v1 without the hybrid layout was not run, and neither was cgroup v1 with `memory.use_hierarchy` of 0;
  in this run it was 1 at the root, the parent and the leaf.
- A level without the memory controller was run on cgroup v2 only; cgroup v1 has no such level.
- `AvailableMemory` was checked for the absence of an error, not for its value.
- The symbolic link case needed a stand-in, because a cgroup file system takes no link.
  It shows that a link that leads back onto a mount is not followed; it does not show a link at another place in a path.
- Only the symbolic link case has a control run with the rule removed.
  The other cases rest on the controls that show the mount in place and on which mount each level came through.
- A cgroup removed or renamed under a kept descriptor was not tried.
