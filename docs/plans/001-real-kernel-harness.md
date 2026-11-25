# 001 — Real-kernel test harness and container visibility

- Status: wip

## Goal

Tests that need an actual cgroup hierarchy can be run from this repository, on both target kernels.
The first thing they answer is what a process inside a container can see, on cgroup v2 above all.

## Scope

In scope:

- A harness under `kerneltest/`, a nested Go module that the library's `./...` does not reach.
- Guest kernels for cgroup v1 (Ubuntu 20.04, 5.4) and cgroup v2 (Ubuntu 24.04, 6.8).
- The visibility scenarios, and the `automemlimit` release comparison on real kernels.
- A guest that runs a real Kubernetes node, under `kerneltest/guest/`,
  to record what the kubelet and the container runtime actually create.

Out of scope:

- Any oomori library code; the scenarios here read kernel files directly or call `automemlimit`.
- Out-of-memory experiments, which are in [004-oom-experiments-and-defaults.md](004-oom-experiments-and-defaults.md).

## Background

The approach for cgroup v1 is proven
([research](../research/2026-11-24-cgroup-v1-container-visibility.md)):
QEMU boots a kernel directly with a hand-made initramfs whose process 1 is a Go program.
That harness tested an earlier implementation outside this repository and was not kept, so it is rebuilt here.

## Steps

- [ ] Create `kerneltest/` with its own `go.mod`: the init program, the scenario runner, a script that fetches the kernels into `tmp/`.
- [ ] Add a `kerneltest` make target and describe it in `.agents/rules/300-testing.md`.
- [ ] cgroup v1 guest on 5.4: mount the memory hierarchy, set `memory.use_hierarchy`, rerun the visibility scenarios.
- [ ] cgroup v2 guest on 6.8: mount cgroup2 and run the same scenarios.
- [x] Container visibility, on both versions:
      own level only or more, which files the namespace root has, any signal of an ancestor's limit, `memory.pressure`.
      Cover the default cgroup namespace, the host namespace, and a parent cgroup with its own limit.
- [x] `automemlimit` v0.7.4, v0.7.5 and v1.0.2 on both kernels, one module file per release under `kerneltest/probe/automemlimit/`:
      limit on the leaf, limit only on an ancestor, no limit, limit above the memory of the machine,
      covered mount point, inside a container, mixed v1 and v2.
- [x] A real pod on cgroup v2: Ubuntu 24.04 with Kubernetes v1.31 in a guest,
      installed with kubeadm, containerd and the systemd cgroup driver.
      Record every container from inside and from the node.
- [x] A real pod on cgroup v1: the same on Ubuntu 20.04 with Kubernetes v1.23.
- [x] Memory reserved on the node, on both guests:
      whether a container without a limit can tell that `kubepods.slice` is below the memory of the machine.
- [x] Docker on both guests and Podman on the cgroup v2 guest, as root and rootless:
      with and without a memory limit, with the cgroupfs and the systemd cgroup driver,
      with either cgroup namespace, privileged, and under a parent cgroup with a lower limit.
- [ ] Podman on cgroup v1, which Ubuntu 20.04 does not package; the owner decides whether another guest is worth it.
- [ ] Rootless Docker.
- [ ] A Kubernetes v1.23 pod with the kubelet on Docker instead of containerd, and with the cgroupfs driver.
- [x] `memory.pressure` of a container while an ancestor's limit, not its own, causes the reclaim.
- [ ] Write the research reports and update the visibility table and the blind spots in `docs/design.md`.

## Verification

- `make kerneltest` runs every scenario on both kernels from a clean checkout, after the kernels are fetched.
- `make test` and `make lint` are unaffected by `kerneltest/`.
- Every cell marked unverified in the visibility table and the cgroup file table of `docs/design.md` has an answer.
- The `automemlimit` comparison has a result for every release in every scenario.
- For each real pod, a research report holds the view from inside and the view from the node of every container,
  together with the kernel, the kubelet, the container runtime and the cgroup driver that produced them.
- For Docker and Podman the same two views are recorded for every combination,
  and `docs/design.md` lists every layout the path resolution has to handle.
- The `memory.pressure` step says whether the value rises under an ancestor's limit,
  and `docs/design.md` records whether it can stand in for an ancestor the container cannot see.

## Outcome

Filled in when the plan is done.
