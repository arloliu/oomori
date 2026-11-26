# What does one sample cost on the target kernels?

- Date: 2026-11-26
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-147-generic, Ubuntu 24.04 guest; both under QEMU with KVM, 2 processors, 4 GiB
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8
- Engine: Docker 26.1.3 on 5.4 and Docker 29.1.3 on 6.8, systemd cgroup driver, image `busybox:1.36`
- Go: 1.26.8, the probe built without cgo and copied in

## Question

[The first run](2026-11-26-sample-cost-by-check-level.md) was on a 6.17 development machine, with cgroup v2 only.
What does a sample cost on the target kernels, inside a container, and on a node whose `mountinfo` is long?

## Method

`kerneltest/guest/vm.sh samplecost` runs the probe in `kerneltest/probe/samplecost`, 5000 samples for each way.
The four ways are those of the first run.
The probe was extended since, so two things differ from it:

- A level is read through four files, not three:
  `cgroup.controllers`, `memory.max`, `memory.current` and `memory.stat` on cgroup v2,
  and `memory.limit_in_bytes`, `memory.usage_in_bytes`, `memory.stat` and `memory.use_hierarchy` on cgroup v1.
- Resolve now does the comparisons: it parses both reads of `mountinfo` and compares the candidate's entry,
  and compares the mount ID of every file with that of its directory.
  Its times are therefore not comparable with the first run; those of the other three ways are.

The probe counts its own system calls, every one of which goes through one wrapper.
On the development machine the counts equalled those of `strace -c` in all four ways.

It ran on the node, in a container with a limit of 256 MiB and no added privilege,
and on the node again inside a private mount namespace holding 1000 more `tmpfs` mounts.
The time is the processor time of the process, user and system.

## Result

Calls and processor time for one sample.

| Where | Levels read | Lines of `mountinfo` | reopen | reopen and check | kept | resolve |
|---|---|---|---|---|---|---|
| 6.8 node | 3 | 90 | 56, 25.0 µs | 104, 44.3 µs | 32, 14.2 µs | 157, 302 µs |
| 6.8 container | 1 | 25 | 24, 12.4 µs | 40, 19.8 µs | 16, 8.0 µs | 54, 68 µs |
| 6.8 node, 1000 more mounts | 3 | 1091 | 56, 25.0 µs | 104, 43.4 µs | 32, 14.6 µs | 195, 1230 µs |
| 5.4 node | 4 | 98 | 72, 26.7 µs | 136, 49.2 µs | 40, 14.4 µs | 178, 261 µs |
| 5.4 container | 1 | 36 | 24, 12.7 µs | 40, 19.8 µs | 16, 8.8 µs | 56, 82 µs |
| 5.4 node, 1000 more mounts | 4 | 1098 | 72, 26.4 µs | 136, 48.6 µs | 40, 14.8 µs | 212, 1077 µs |

In every run a kept descriptor of the usage file and of `memory.stat` read the 64 MiB the probe had just written,
as a new descriptor did.

## Conclusion

Per sample, averaged over ten samples:

| Rule | 6.8 node | 6.8 container | 6.8 node, long `mountinfo` | 5.4 node | 5.4 container | 5.4 node, long `mountinfo` |
|---|---|---|---|---|---|---|
| check every file on every sample, resolve on every tenth | 70 µs | 25 µs | 162 µs | 70 µs | 26 µs | 151 µs |
| check once, reopen the files | 25 µs | 12 µs | 25 µs | 27 µs | 13 µs | 26 µs |
| check once, keep the files open | 14 µs | 8 µs | 15 µs | 14 µs | 9 µs | 15 µs |

1. The two target kernels cost about the same, and about what the 6.17 machine cost.
2. Reading the files does not depend on the length of `mountinfo`; resolving does.
   With about 1100 lines one resolution takes over a millisecond, four times what it takes with about 100.
3. With a sample every 100 ms, the rule that resolves on every tenth sample uses about 0.07% of one processor on a node,
   0.16% on a node with a long `mountinfo`, and 0.03% in a container.
   Checking once uses 0.03% or less everywhere.
   The difference is larger than the first run found, and still small.

## Limits

- Guests with two virtual processors; times on other hardware will differ, and the counts will not.
- The 1000 extra mounts were `tmpfs` mounts in a private namespace.
  A node that runs many containers has other kinds of mount, and its lines are longer.
- No cgroup had many descendants, so the cost of `memory.stat` on a large hierarchy was not measured.
- One level in the container and three or four on the node; a hierarchy five levels deep was not run.
- Resolve walks one candidate.
  A process with several candidate mounts pays for each.
- The probe goes on to the next candidate after any failed walk, where the design fails outright on a mount ID it cannot read.
  No walk failed in these runs.
