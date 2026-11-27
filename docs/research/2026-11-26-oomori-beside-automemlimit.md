# oomori's total and available memory beside automemlimit

- Date: 2026-11-26
- Kind: measurement on real kernels; hosts, Docker containers and Kubernetes pods
- Go: 1.26.8, `CGO_ENABLED=0`

This extends [2026-11-25-automemlimit-real-kernels.md](2026-11-25-automemlimit-real-kernels.md).
Its three release columns were reproduced unchanged,
and this file answers the point that file left unmeasured:
what oomori's total memory function adds, and whether `memlimit`'s own fallback already supplies it.

The guests are the ones of that report, booted again from their disks.
Its environment table still holds, except `MemTotal` and the limit of `kubepods.slice`, which read a few kB differently after the reboot.

| | cgroup v2 guest | cgroup v1 guest |
|---|---|---|
| Distribution | Ubuntu 24.04, systemd 255 | Ubuntu 20.04, systemd 245 |
| Kernel | 6.8.0-147-generic | 5.4.0-216-generic |
| cgroup layout | unified | hybrid: the controllers on v1, plus a cgroup2 mount with no controllers |
| Docker | 29.1.3 | 26.1.3 |
| Kubernetes | v1.31.14 on containerd 2.2.1 | v1.23.17 on containerd 1.7.24 |
| `MemTotal` | 4009856 kB (4106092544 bytes) | 4013940 kB (4110274560 bytes) |
| `kubepods.slice` limit | 3569221632 | 3573403648 |

Docker used the systemd cgroup driver on both, as `docker info` reported.
The node reserves 512 MiB for the system, so the limit of `kubepods.slice` is `MemTotal` less that amount.

## Question

On the fifteen scenarios of the earlier report, what do oomori's `TotalMemory` and `AvailableMemory` return?
How does that compare with `memlimit.FromCgroup()` of v1.0.2, and with the same reader composed with `memlimit`'s fallback to the memory of the machine?

## Method

The scenarios and the wrapper are those of the earlier report (`kerneltest/guest/automemlimit.sh`).
Three columns are new:

- "v1.0.2 with fallback": `memlimit.ApplyFallback(memlimit.FromCgroup, memlimit.FromSystem)` of v1.0.2, built by `kerneltest/probe/automemlimit/` with `-fallback`;
- "oomori total": `oomori.TotalMemory()`;
- "oomori available": `oomori.AvailableMemory()`.

The two oomori columns come from `kerneltest/probe/resolve/` with `-cell total` and `-cell available`.
`OOMORI_MEMORY_LIMIT` was not set.

Each scenario was run once, and the tables are from that run.
The run was repeated once on each guest after the script was made to report a copy into a pod that fails:
every column but "oomori available" was the same, apart from `MemTotal` on 6.8,
which read 12 kB lower after the reboot, and the cells that follow from it.
The output of `vm.sh automemlimit` of the earlier run and of this one were compared:
the three release columns are identical on both kernels,
except the two pod rows on 5.4 whose value is the limit of `kubepods.slice`, which changed with `MemTotal`.
On 6.8 the same two rows changed in the "Tightest" column and nowhere else.

## Result

"Tightest" is the lowest cgroup limit that applies to the process, as the scenario sets it up.
A cell holds the number returned, or the error.
As in the earlier report, "not limited" is the error `memory is not limited`,
and "parse error" is
`failed to parse memory.limit_in_bytes value: strconv.ParseUint: parsing "": invalid syntax`.
"oomori available" differs from run to run, because it depends on the usage at that moment.

### cgroup v2, kernel 6.8

| Scenario | Tightest | v0.7.4 | v0.7.5 | v1.0.2 | v1.0.2 with fallback | oomori total | oomori available |
|---|---|---|---|---|---|---|---|
| host service, limit 300M | 314572800 | 314572800 | 314572800 | 314572800 | 314572800 | 314572800 | 313122816 |
| host service, no limit, slice limited to 128M | 134217728 | not limited | 134217728 | 134217728 | 134217728 | 134217728 | 132792320 |
| host service, limit 1G, slice limited to 128M | 134217728 | 1073741824 | 134217728 | 134217728 | 134217728 | 134217728 | 132722688 |
| host service, no limit anywhere | none | not limited | not limited | not limited | 4106092544 | 4106092544 | 3145175040 |
| host service, limit 64G, above the memory of the machine | 68719476736 | 68719476736 | 68719476736 | 68719476736 | 68719476736 | 4106092544 | 3142176768 |
| host service, limit 300M, covered | 314572800 | not limited | 314572800 | 314572800 | 314572800 | 314572800 | 313024512 |
| docker, limit 256m | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 267014144 |
| docker, no limit | none | not limited | not limited | not limited | 4106092544 | 4106092544 | 2953113600 |
| docker, no limit, parent limited to 128M | 134217728 | not limited | not limited | not limited | 4106092544 | 4106092544 | 2955587584 |
| docker, limit 1g, parent limited to 128M | 134217728 | 1073741824 | 1073741824 | 1073741824 | 1073741824 | 1073741824 | 1072316416 |
| docker, limit 256m, cgroup namespace of the host | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 266854400 |
| pod, container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 266326016 |
| pod, no limit, bounded by `kubepods.slice` | 3569221632 | not limited | not limited | not limited | 4106092544 | 4106092544 | 2919129088 |
| pod, container without a limit beside a limited one | 3569221632 | not limited | not limited | not limited | 4106092544 | 4106092544 | 2904559616 |
| pod, privileged container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 265900032 |

### cgroup v1, kernel 5.4

| Scenario | Tightest | v0.7.4 | v0.7.5 | v1.0.2 | v1.0.2 with fallback | oomori total | oomori available |
|---|---|---|---|---|---|---|---|
| host service, limit 300M | 314572800 | 314572800 | 314572800 | 314572800 | 314572800 | 314572800 | 313114624 |
| host service, no limit, slice limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 132800512 |
| host service, limit 1G, slice limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 132603904 |
| host service, no limit anywhere | none | not limited | not limited | not limited | 4110274560 | 4110274560 | 3087577088 |
| host service, limit 64G, above the memory of the machine | 68719476736 | 68719476736 | 68719476736 | 68719476736 | 68719476736 | 4110274560 | 3088556032 |
| host service, limit 300M, covered | 314572800 | parse error | parse error | 314572800 | 314572800 | 314572800 | 312705024 |
| docker, limit 256m | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 266588160 |
| docker, no limit | none | not limited | not limited | not limited | 4110274560 | 4110274560 | 3071188992 |
| docker, no limit, parent limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 132284416 |
| docker, limit 1g, parent limited to 128M | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 134217728 | 132358144 |
| docker, limit 256m, private cgroup namespace | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 266592256 |
| pod, container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 265490432 |
| pod, no limit, bounded by `kubepods.slice` | 3573403648 | 3573403648 | 3573403648 | 3573403648 | 3573403648 | 3573403648 | 3058954240 |
| pod, container without a limit beside a limited one | 3573403648 | 3573403648 | 3573403648 | 3573403648 | 3573403648 | 3573403648 | 3054968832 |
| pod, privileged container limited to 256Mi | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 268435456 | 265834496 |

## Conclusion

1. `TotalMemory` equals `FromCgroup` of v1.0.2 in every row except two kinds.
   In the first, v1.0.2 returns "not limited" and oomori returns the memory of the machine:
   no limit readable, which is every row with no limit on either kernel and, on 6.8, the rows where only a parent has one.
   In the second, the 64G row, v1.0.2 returns 68719476736 and oomori returns the memory of the machine, 4106092544 on 6.8 and 4110274560 on 5.4.
2. `memlimit`'s fallback supplies the first kind and not the second.
   With the fallback the no-limit rows return the memory of the machine, the same number as oomori;
   the 64G row still returns 68719476736.
   The "v1.0.2 with fallback" and "oomori total" columns differ in that one row on each kernel and nowhere else.
3. On cgroup v2, in a container or pod in its own cgroup namespace, a limit on a parent is read by none of them.
   The rows are "docker, no limit, parent limited to 128M", "docker, limit 1g, parent limited to 128M" and the two pods bounded by `kubepods.slice`.
   In the first and the pods oomori returns the memory of the machine, 4106092544, against a tightest limit of 134217728 and 3569221632.
   In the second it returns the container's own limit, 1073741824, against 134217728.
   All of these are too high, as are the three releases and the fallback in the same rows.
   This is the blind spot the design names ("Known blind spots").
   Its remedy is the bound the caller supplies in `OOMORI_MEMORY_LIMIT` ("A limit supplied by the caller").
   This run did not exercise it.
4. On cgroup v1 the limit of an ancestor is found in every such row by all of them.
   The four rows return the tightest limit in every release column, in the fallback column and in "oomori total".
5. The covered mount row, "host service, limit 300M, covered":
   on 6.8, v0.7.4 returns "not limited" and every other column of totals returns 314572800;
   on 5.4, v0.7.4 and v0.7.5 return "parse error" and every other column of totals, "oomori total" included, returns 314572800.
   "oomori available" is not a total, and reads just below it on both.
6. `AvailableMemory` returned a number and no error in all thirty runs, fifteen on each kernel.
   Where a cgroup limit decides, it sits just below the total:
   313122816 against 314572800 in the first row on 6.8, and 313114624 against 314572800 on 5.4.
   Where the machine decides, it sits well below it:
   3145175040 against 4106092544 in the host row with no limit anywhere on 6.8, and 3087577088 against 4110274560 on 5.4.
   In the two pods bounded by `kubepods.slice` on 5.4 it reads 3058954240 and 3054968832 against a total of 3573403648.
   The function returns the least of the room under each limit and the available memory of the machine,
   and the rows with no limit on that guest, where only the machine decides, read between 3071188992 and 3088556032.
   So these two rows are consistent with the machine being the lower term;
   `MemAvailable` was not recorded beside them, so this run does not show it directly.

What oomori's total adds over `FromCgroup` of v1.0.2 is, by row kind:
a number where v1.0.2 returns an error for no limit, which `memlimit`'s fallback also gives,
and the memory of the machine in place of a limit above it, which the fallback does not.
It reads no limit that v1.0.2 misses.
So for the total alone, v1.0.2 with its fallback would have been enough in every scenario but one,
the limit above the memory of the machine.
On cgroup v2 it shares the blind spot of every column in the parent-limited rows.

## Limits

- The tables hold one run per scenario; one repeat was compared with it, as Method says.
- One kernel build, one Docker version and one Kubernetes version per cgroup version.
- `OOMORI_MEMORY_LIMIT` was not set in any run, and `memlimit.Set` was not exercised.
- The value of `AvailableMemory` was not checked against an independent reading of the usage.
- The fallback was measured for v1.0.2 only.
- The covered mount was made by hand with `unshare` and `mount --bind`, as in the earlier report.
- In the pods the probes ran through `kubectl exec`, in the container's cgroup and namespaces.
