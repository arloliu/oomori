# automemlimit v0.7.4, v0.7.5 and v1.0.2 compared

- Date: 2026-11-25
- Kind: source comparison of three releases, plus one measurement on a real kernel
- Measured on: kernel 6.17, cgroup v2, Go 1.26.8, a transient systemd user service on the host
- Library: `github.com/KimMachineGun/automemlimit`; v1.0.2 was released on 2026-11-04 under the same module path

## Question

oomori leaves setting `GOMEMLIMIT` to `automemlimit/memlimit`.
What does each release get right, and what is left for oomori's total memory function to add?

## Measured: cgroup v2 limits on a host

One small program per release prints the result of `memlimit.FromCgroup()`.
Each ran as a transient systemd user service inside a transient user slice.

| Scenario | v0.7.4 | v0.7.5 | v1.0.2 |
|---|---|---|---|
| no limit at any level | `ErrNoLimit` | `ErrNoLimit` | `ErrNoLimit` |
| leaf 300M, slice unlimited | 314572800 | 314572800 | 314572800 |
| leaf unlimited, slice 256M | `ErrNoLimit` (wrong) | 268435456 | 268435456 |
| leaf 1G, slice 256M | 1073741824 (wrong) | 268435456 | 268435456 |

- v0.7.4 does not see a limit on a parent slice.
  v0.7.5 and v1.0.2 do.
- v0.7.5 and v1.0.2 agree on these four scenarios.
  Their differences are in mount selection and in mixed v1 and v2 systems, which this machine cannot exercise.

## Read from source

Everything in this table was read, not run, except the first row, which the measurement above confirms.

| | v0.7.4 | v0.7.5 | v1.0.2 |
|---|---|---|---|
| cgroup v2 limit | `memory.max` of the leaf only | walks up to the mount point and takes the least | as v0.7.5 |
| cgroup v1 limit | the lesser of `memory.limit_in_bytes` and `hierarchical_memory_limit` | same | same |
| v1 and v2 both present | tries v2 first, v1 only if that fails | same | uses v1 whenever a v1 memory controller exists |
| mount selection | the first matching mountinfo entry | same code | tries every entry whose resolved path exists, prefers the deepest path, and returns an error when entries disagree on the limit |
| no limit | `ErrNoLimit`; `GOMEMLIMIT` is left alone | same | `ErrNoLimit`; `GOMEMLIMIT` is set to `math.MaxInt64` |
| memory of the machine | `FromSystem`; becomes the fallback when `AUTOMEMLIMIT_EXPERIMENT=system` | same | `FromSystem`; the experiment flag is gone and the fallback is composed by hand |
| limit above the memory of the machine | not handled | not handled | not handled |
| entry point | `SetGoMemLimitWithOpts`; returns 0 when it skips or fails | same | `Set`; returns the previous limit when it skips or fails; adds `WithMin`; `WithRefreshInterval` takes a context |
| removed | — | — | `SetGoMemLimit*`, `FromCgroupV1`, `FromCgroupV2`, `FromCgroupHybrid`, `WithEnv`, `AUTOMEMLIMIT_EXPERIMENT`, `AUTOMEMLIMIT_DEBUG` |
| custom limit source | `WithProvider`; `Provider` is `func() (uint64, error)` | same | same |

The v1.0.2 column was checked against the list of changes in its README.

`memlimit/cgroups.go` differs between v0.7.4 and v0.7.5 in one place only: the walk up the cgroup v2 hierarchy.

Common to all three:

- They resolve the real cgroup path from `/proc/self/mountinfo` and `/proc/self/cgroup`, which is the right approach.
- They report a limit and never usage.
- Getting the memory of the machine when there is no limit means `ApplyFallback(FromCgroup, FromSystem)`.
  That falls back on any error, so a parse failure is hidden too.

## Conclusion

- A consumer on v0.7.4 should move to v0.7.5 or later:
  on cgroup v2 the older release ignores limits on parent slices.
- With v1.0.2, three things remain for oomori's total memory function:
  returning the memory of the machine when there is no limit without hiding errors,
  capping a limit that is above the memory of the machine,
  and a behaviour with covered mount points that is tested on real kernels.

## Limits

- Only four host-level cgroup v2 scenarios were measured, on 6.17 rather than on the target kernel 6.8.
- Not measured: cgroup v1, inside a container, a covered mount point, a mixed v1 and v2 system.
  The covered mount point was measured for v0.7.4 only, in
  [2026-11-24-cgroup-v1-container-visibility.md](2026-11-24-cgroup-v1-container-visibility.md).
- The unit tests of v1.0.2 itself were not run.
