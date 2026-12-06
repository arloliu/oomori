# 023 — The files of a cgroup level kept open

- Status: wip

## Goal

Find out whether a guard costs less when it keeps the memory files of each cgroup level open and reads them with `pread`,
and build it if it does.
Today a sample opens each file anew, relative to the kept directory of its level, reads it and closes it.
Open question 5 of the [design](../design.md#open-questions) left the kept files as a limit, by the owner's choice of 2026-12-03;
the owner reopened it on 2026-12-06, after the system calls of a sample were counted
([report](../research/2026-12-06-sample-system-calls-and-guard-layout.md)):
on a workstation the reads of eleven files took 12 µs through kept descriptors where they took 25 µs opened anew,
and 73 µs where they took 119 µs when 100 ms lay between two samples.

## Scope

In scope:

- The files a level is read through stay open from the resolution that checked their mount until the levels are resolved again:
  the limit, the usage and `memory.stat`; on cgroup v1 `memory.use_hierarchy` as well;
  and `cgroup.controllers` of a cgroup v2 level without the memory controller.
  The descriptor that is kept is the one whose mount was checked.
- Each read starts at offset 0 and goes to the end of the file, as before.
- A read that fails makes the sample resolve again, as a failed open does today.
- The documents: the design where it says the files are opened anew, the known blind spots, open questions 5 and 18, the guide.

Out of scope:

- `tasks` of cgroup v1, which stays opened anew at every sample.
  Whether a kept descriptor of it shows a process that moved was not measured,
  and the check that reads it exists to find a cgroup replaced under the same path.
- `/proc/self/cgroup` and `/proc/meminfo`, which stay opened anew.
  The source of the first hands out a new reader at each call, which the fixtures of the tests rely on,
  and the reader of the machine has nothing that closes a descriptor.
  On a workstation they are two of the five files of a sample with one level.
- The look for `memory.max` at a level taken for the real root: it is an open that is expected to fail.
- How often a sample reads `memory.stat`, and the interval.

Depends on the commit that reads a sample's files by the bare descriptor, which this plan's branch is stacked on.

## Steps

- [ ] The kept files, with the unit tests:
      a file that changed is read anew, a read that fails resolves again, and every descriptor is closed on every path.
- [ ] A review of the change by another model, before anything is measured.
- [ ] Correctness on the target kernels, 5.4 with cgroup v1 and 6.8 with cgroup v2:
      `vm.sh resolve`, and `vm.sh guard rename`, where the guard's own cgroup is replaced under the same path.
- [ ] The cost on 6.8, the guard alone at 100 ms for 30 s, the build before and the build after in turn:
      in a container, where the guard sees one level, and in a scope on the node, where it sees two;
      first two runs of the build before in each place, for the noise, then four pairs.
      The load of the host is logged beside the runs.
- [ ] The design, the guide and the changelog, and the report; or, if the condition below fails, the report alone.

## Verification

- `make lint` and `make test`.
- `vm.sh resolve` gives the lines of `OK` it gave before on each kernel, 106 on 6.8 and 96 on 5.4, and none that failed.
- `vm.sh guard rename`: the guard follows the new cgroup on both kernels, as before.
- The cost, in the container on 6.8:
  the processor time of the guard for each interval, less that of the control with two tickers,
  is lower by a tenth or more at the median of the four pairs,
  and the difference is larger than that between the two first runs of the build before.
  If it is not, the kept files are not built: the plan is dropped and the report says what was measured.
  The scope with two levels is reported and not judged.

## Outcome
