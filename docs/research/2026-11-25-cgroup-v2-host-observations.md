# cgroup v2: observations on a host

- Date: 2026-11-25
- Kind: files inspected on one machine; one behaviour of systemd measured
- Environment: kernel 6.17, cgroup v2 only, systemd as the cgroup manager

## Question

Does cgroup v2 give a process any way to learn an ancestor's limit without reading the ancestor's directory,
as `hierarchical_memory_limit` does on cgroup v1?

## Findings

1. `memory.stat` of a non-root cgroup has 70 lines and none of them is a limit:
   nothing matches `limit`, `hierarch` or `max`.
2. The memory files in that cgroup directory are
   `memory.current`, `memory.events`, `memory.events.local`, `memory.high`, `memory.low`, `memory.max`, `memory.min`,
   `memory.numa_stat`, `memory.oom.group`, `memory.peak`, `memory.pressure`, `memory.reclaim`, `memory.stat`,
   and the `memory.swap.*` and `memory.zswap.*` files.
   None of them reports an effective or inherited limit.
3. The real root cgroup has neither `memory.max` nor `memory.current`.
4. A process on the host can read `memory.max` of every ancestor up to the mount point.
5. In a systemd slice name, `-` means nesting:
   a unit placed in `a-b.slice` ends up under `a.slice/a-b.slice`.
   A test that wants exactly one parent level must use a slice name without `-`.

## Consequences for the design

- On cgroup v2, an ancestor's limit is known only if the ancestor's directory is visible.
  A process on the host has that; whether a process in a container does is not known.
- The root of the hierarchy has to be handled as "no limit files", not as an error.

## Limits

- One cgroup on one machine was inspected, on the host, not inside a container.
- The kernel is 6.17, not the target 6.8.
- Finding 3 was recorded on 2026-11-24 and not re-checked on this date.
- What a cgroup v2 pod sees is settled by
  [../plans/001-real-kernel-harness.md](../plans/001-real-kernel-harness.md).
