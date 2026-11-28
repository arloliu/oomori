# The guard follows a cgroup renamed under its path

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in

## Question

On cgroup v1 a cgroup can be renamed away, a new one made under its name and the process moved into it,
and a guard then reads the old cgroup through what it keeps
([report](2026-11-28-cgroup-replaced-under-path.md)).
The guard now requires, after the reads of each sample,
that `tasks` of the process's own level list the process's main thread,
and resolves the levels again when it does not.
Does the guard then read the new cgroup, and when?

## Method

`kerneltest/guest/vm.sh guard rename` runs the `watch` mode of `kerneltest/probe/guard` on the node,
in a systemd scope with a limit of 384 MiB.
The probe runs oomori's guard at 100 ms and prints its state, total and levels whenever they change.
After 3 s the script renames the scope's cgroup, makes a new one under its name with a limit of 320 MiB,
and moves the process into it; 3 s later it removes the old cgroup.
Where the rename is refused, it moves the process to the root, removes the cgroup if systemd has not,
makes it again with 320 MiB and moves the process back.

As a control, the same run on 5.4 used a build with the check of membership switched off.

## Result

| Kernel, build | Rename | Total before | Total after | When the total changed |
|---|---|---|---|---|
| 5.4, with the check | allowed | 384 MiB | 320 MiB | 3.3 s, the first sample after the move |
| 5.4, without the check | allowed | 384 MiB | 320 MiB | 6.3 s, the first sample after the old cgroup was removed |
| 6.8 | refused | 384 MiB | 320 MiB | 3.3 s, the first sample after the cgroup was made again |

The probe saw the guard healthy throughout every run, and never saw an error;
it reads the guard's statistics every 100 ms, so an error mended by the next sample could pass unseen.
Without the check, for the 3 s between the move and the removal,
the guard reported the old cgroup's limit of 384 MiB while the process was in the new one with 320 MiB.

## Conclusion

1. With the check of membership, on cgroup v1,
   a guard reads the new cgroup on the first sample after the process is moved into a cgroup made under the old name.
2. Without it, the guard reads the old cgroup for as long as the old one exists.
3. On cgroup v2 the rename is refused, and a cgroup removed and made again is followed without the check.

## Limits

- One run each, on the node only, by root, in a systemd scope.
- The check was not run inside a container, nor with the process's own level hidden.
- What reading `tasks` costs a sample, on a cgroup with many threads, was not measured.
