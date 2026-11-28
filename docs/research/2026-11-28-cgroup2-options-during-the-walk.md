# The options of cgroup v2 changed during the walk

- Date: 2026-11-28
- Kind: measurement on a real kernel
- Kernel: 6.8.0-151-generic, Ubuntu 24.04 guest under QEMU with KVM, 4 GiB
- cgroup: v2
- Go: 1.26.8, the probe built without cgo and copied in

## Question

cgroup v2 has one superblock for the machine,
and a mount of cgroup2 from the initial user namespace sets its options for every mount of it
([observer report](2026-11-28-mount-observer.md)).
The resolver compared the whole entry of each candidate in its second read of `mountinfo`, the options included,
so a change of them between the two reads failed the resolution, and at `New` the guard.
The comparison now leaves the options of cgroup v2 out.
Does a resolution then pass when the options change during its walk, and does it read the real files?

## Method

`kerneltest/guest/vm.sh resolve` runs `resolve.sh` as root on the node, with oomori's own resolver,
as in the [report on the resolver held between its steps](2026-11-28-resolver-held-between-steps.md).
The scenario sets the options with `mount -o remount,nsdelegate,memory_recursiveprot /sys/fs/cgroup`,
holds the resolver before its second read of `mountinfo`,
mounts cgroup2 without options elsewhere, checks that the candidate's entry now shows `rw` alone,
and lets the resolver go on.
It sets the options again at the end.

## Result

The mount of cgroup2 cleared the options, and the candidate's entry showed them cleared before the second read.
The resolution passed with three levels through the candidate, mount 287 at `/sys/fs/cgroup`,
and the leaf and its parent read their limits of 268435456 and 536870912.
Every other scenario of `resolve.sh` passed as before.

## Conclusion

With the options of cgroup v2 left out of the comparison,
a change of them during the walk no longer fails the resolution, and the resolution reads the real files.

## Limits

- One guest, on the node only, by root.
- The run without the change was not repeated.
  That the old comparison fails on the same change rests on its unit test and on the change seen in a run of the observer,
  not on a held resolver.
