# 001 — Real-kernel measurements and container visibility

- Status: done

## Goal

Tests that need an actual cgroup hierarchy can be run from this repository, on both target kernels.
The first thing they answer is what a process inside a container can see, on cgroup v2 above all.

## Scope

In scope:

- Guests under QEMU for cgroup v1 (Ubuntu 20.04, kernel 5.4) and cgroup v2 (Ubuntu 24.04, kernel 6.8),
  booted and driven by the scripts in `kerneltest/guest/`.
- A real Kubernetes node, Docker and Podman in those guests,
  to record what the kubelet and the container engines actually create.
- The visibility scenarios, and the `automemlimit` release comparison on real kernels.

Out of scope:

- Any oomori library code; the scenarios here read kernel files directly or call `automemlimit`.
- Out-of-memory experiments, which are in [004-oom-experiments-and-defaults.md](004-oom-experiments-and-defaults.md).
- A second harness that boots a kernel directly with a hand-made initramfs, and a make target for it.
  The plan started with one; the owner dropped it once the guests had answered what it was for.
- Podman on cgroup v1.
  Ubuntu 20.04 does not package it, and the owner decided not to add a guest for it.
- Rootless Docker, and a Kubernetes v1.23 pod with the kubelet on Docker and the cgroupfs driver.
  The owner moved both out of scope on 2026-11-27.

## Background

An earlier measurement on cgroup v1
([research](../research/2026-11-24-cgroup-v1-container-visibility.md))
booted a kernel directly with a hand-made initramfs and set the mounts up by hand.
The guests here run the distribution's own image with a real kubelet and real container engines instead,
and their results agree with that measurement wherever the two overlap.

## Steps

- [x] Scripts that fetch the Ubuntu cloud images, boot a guest and install a single-node cluster in it.
- [x] Container visibility, on both versions:
      own level only or more, which files the namespace root has, any signal of an ancestor's limit, `memory.pressure`.
      Cover the default cgroup namespace, the host namespace, and a parent cgroup with its own limit.
- [x] `automemlimit` v0.7.4, v0.7.5 and v1.0.2 on both kernels, one module file per release under `kerneltest/probe/automemlimit/`:
      limit on the leaf, limit only on an ancestor, no limit, limit above the memory of the machine,
      covered mount point, inside a container, and the hybrid layout, which is what the cgroup v1 guest runs.
- [x] A real pod on cgroup v2: Ubuntu 24.04 with Kubernetes v1.31 in a guest,
      installed with kubeadm, containerd and the systemd cgroup driver.
      Record every container from inside and from the node.
- [x] A real pod on cgroup v1: the same on Ubuntu 20.04 with Kubernetes v1.23.
- [x] Memory reserved on the node, on both guests:
      whether a container without a limit can tell that `kubepods.slice` is below the memory of the machine.
- [x] Docker on both guests and Podman on the cgroup v2 guest, as root and rootless:
      with and without a memory limit, with the cgroupfs and the systemd cgroup driver,
      with either cgroup namespace, privileged, and under a parent cgroup with a lower limit.
- [x] `memory.pressure` of a container while an ancestor's limit, not its own, causes the reclaim.
- [x] Write the research reports and update the visibility table and the blind spots in `docs/design.md`.
- [x] Run every verb of `kerneltest/guest/vm.sh` that applies on each guest from a clean checkout;
      `pressure` applies to the cgroup v2 guest only.
      Record for each verb whether it ran, did not apply or failed.
      The scripts grew while the guests were up, and `node-dump.sh` in its current form has only run on cgroup v1.
      Record, 2026-11-26, from a new clone and a new guest each:
      on 6.8 `fetch`, `up`, `provision`, `probe`, `reserved`, `containers`, `pressure` and `automemlimit` ran;
      on 5.4 the same ran except `pressure`, which did not apply, and Podman inside `containers`, which has no package there.
      The output supports every statement of the five reports.
      `reserved.sh` had a race after its restart of the kubelet; it was fixed and run again on both guests,
      from the working tree and not from a clone, as were the later verbs `mountid`, `samplecost` and `descriptors`
      ([report](../research/2026-11-26-downward-api-after-kubelet-restart.md)).

## Verification

- `kerneltest/guest/vm.sh` runs every scenario that applies on each guest from a clean checkout, one verb after another.
- `make test` and `make lint` are unaffected by `kerneltest/`.
- Every cell marked unverified in the visibility table and the cgroup file table of `docs/design.md` has an answer,
  or names the plan that measures it.
- The `automemlimit` comparison has a result for every release in every scenario.
- For each real pod, a research report holds the view from inside and the view from the node of every container,
  together with the kernel, the kubelet, the container runtime and the cgroup driver that produced them.
- For Docker and Podman the same two views are recorded for every combination,
  and `docs/design.md` lists every layout the path resolution has to handle.
- The `memory.pressure` step says whether the value rises under an ancestor's limit,
  and `docs/design.md` records whether it can stand in for an ancestor the container cannot see.

## Outcome

Built: `kerneltest/guest/vm.sh` and the scripts beside it,
which fetch the Ubuntu cloud images, boot a cgroup v1 guest on 5.4 and a cgroup v2 guest on 6.8 under QEMU,
install a single-node Kubernetes cluster with Docker and Podman in each, and run every scenario as one verb.
The probes are under `kerneltest/probe/`, one module each.

Research files:

- [a Kubernetes v1.31 pod](../research/2026-11-25-k8s-1.31-pod-visibility.md) and
  [a Kubernetes v1.23 pod](../research/2026-11-25-k8s-1.23-pod-visibility.md):
  on cgroup v2 an unprivileged container sees only its own level;
  on cgroup v1 the path has to be taken relative to the root field of the mount.
- [Docker and Podman](../research/2026-11-25-docker-podman-visibility.md):
  the same rule for the path held in all 41 cases.
- [memory reserved on the node](../research/2026-11-25-k8s-reserved-memory.md):
  on cgroup v2 a container without a limit cannot tell, which led to the bound of `OOMORI_MEMORY_LIMIT`;
  [the downward API after a restart of the kubelet](../research/2026-11-26-downward-api-after-kubelet-restart.md)
  once handed a container the allocatable memory from before the change.
- [`memory.pressure` under a parent's limit](../research/2026-11-25-memory-pressure-under-parent-limit.md):
  the totals rise, but the signal is small.
- [`automemlimit` on the target kernels](../research/2026-11-25-automemlimit-real-kernels.md):
  v0.7.4 misses a limit that is not on the leaf on cgroup v2; v0.7.5 is right on cgroup v2 wherever the limit can be read.

The visibility table, the layouts the path resolution handles and the blind spots are in `docs/design.md`.

How it differs from the plan:

- The harness that booted a kernel directly with a hand-made initramfs was dropped
  once the guests had answered what it was for.
- Podman on cgroup v1, rootless Docker and a kubelet on Docker were moved out of scope by the owner;
  `docs/design.md` labels them unverified.
- The clean-checkout run of 2026-11-26 covered the verbs that existed then;
  `reserved` after its fix and the later verbs ran from the working tree, not from a clone.
