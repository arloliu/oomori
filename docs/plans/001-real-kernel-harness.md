# 001 — Real-kernel test harness and container visibility

- Status: todo

## Goal

Tests that need an actual cgroup hierarchy can be run from this repository, on both target kernels.
The first thing they answer is what a process inside a container can see, on cgroup v2 above all.

## Scope

In scope:

- A harness under `kerneltest/`, a nested Go module that the library's `./...` does not reach.
- Guest kernels for cgroup v1 (Ubuntu 20.04, 5.4) and cgroup v2 (Ubuntu 24.04, 6.8).
- The visibility scenarios, and the `automemlimit` release comparison on real kernels.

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
- [ ] Container visibility, on both versions:
      own level only or more, which files the namespace root has, any signal of an ancestor's limit, `memory.pressure`.
      Cover the default cgroup namespace, the host namespace, and a parent cgroup with its own limit.
- [ ] `automemlimit` v0.7.4, v0.7.5 and v1.0.2 on both kernels, one small module per release under `kerneltest/probe/`:
      limit on the leaf, limit only on an ancestor, no limit, limit above the memory of the machine,
      covered mount point, inside a container, mixed v1 and v2.
- [ ] If a Kubernetes v1.23 or v1.31 node is available, repeat the visibility scenarios in a real pod.
- [ ] Write the research reports and update the visibility table and the blind spots in `docs/design.md`.

## Verification

- `make kerneltest` runs every scenario on both kernels from a clean checkout, after the kernels are fetched.
- `make test` and `make lint` are unaffected by `kerneltest/`.
- Every cell marked unverified in the visibility table and the cgroup file table of `docs/design.md` has an answer.
- The `automemlimit` comparison has a result for every release in every scenario.

## Outcome

Filled in when the plan is done.
