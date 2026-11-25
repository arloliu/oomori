# cgroup v1: what a container can see

- Date: 2026-11-24
- Kind: measurement on real kernels
- Kernels: Ubuntu 20.04 `5.4.0-216-generic`, and Alpine 3.18 `vmlinuz-virt` 6.1.128 as a second version
- cgroup: v1 memory controller
- Provenance: transcribed on 2026-11-25 from working notes of the run; not rerun for this report

## Question

Inside a cgroup v1 container, which limits and which usage can a process read?
The development machine has only cgroup v2, so this needs a guest kernel.

## Method

- QEMU boots the kernel directly with a hand-made initramfs; no full machine image is needed.
  Without hardware virtualisation one run takes under a minute.
- Process 1 is a Go program.
  It mounts the v1 memory hierarchy, creates cgroups, switches mount namespace and runs the scenarios one by one.
- The container cases are simulated with `mkdir`, bind mounts and a mount namespace,
  which produce the same kernel state as a container runtime that mounts only the container's own cgroup.
- On 5.4 the program first writes 1 to `memory.use_hierarchy` of the root cgroup.
  systemd does this at boot; a hand-made init has to do it itself.

Eleven scenarios ran on each kernel and gave the same results on both.

## Findings

1. A container sees only its own cgroup.
   Its ancestors, such as the pod, are not mounted into it.
2. `hierarchical_memory_limit` in the container's own `memory.stat` reports the least limit of the whole hierarchy,
   including ancestors that are not mounted.
   So a pod limit is readable from inside a container that has no limit of its own.
3. Usage is readable only for the container's own cgroup.
   The usage of other containers in the pod, and of other pods on the node, is not.
4. `/proc/meminfo` inside the container shows the values of the whole machine,
   so `MemAvailable` is the only view of node-level pressure.
5. The "no limit" value is `9223372036854771712`:
   the top of the `int64` range rounded down to the page size.
6. On 5.4, an ancestor's limit applies to its children only when `memory.use_hierarchy` of the root is 1.
7. When a later mount covers an earlier one at the same mount point, the process sees the later one.
   `automemlimit` v0.7.4 picks the first matching mountinfo entry, resolves the covered hierarchy and fails to read it.
   In that run `GOMEMLIMIT` then came from the memory of the machine,
   which v0.7.4 does only when a fallback to system memory is configured.
8. With the layout a container runtime really produces, where the mount's root is the container's own cgroup path,
   the path resolves correctly.

## Consequences for the design

- Inside a cgroup v1 pod, the limit of the whole hierarchy is available but only the container's own usage is.
  Computing the room left level by level is possible only for a process that runs directly on the host.
- The limit of a level must be the lesser of `memory.limit_in_bytes` and `hierarchical_memory_limit`.
  Treating "this cgroup has no limit" as unlimited gives a wrong answer for a container without a limit in a pod that has one.

## Limits

- No real systemd, Docker or Kubernetes was involved; the kernel state was built by hand.
  A real Kubernetes v1.23 node is still to be checked.
- The code under test was an earlier implementation outside this repository,
  and the harness was not kept in any repository.
  Rebuilding it here is part of [../plans/001-real-kernel-harness.md](../plans/001-real-kernel-harness.md).
- The scenario list was not preserved in detail, only the findings above.
