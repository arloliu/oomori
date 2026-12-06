# The files of a cgroup level kept open

- Date: 2026-12-06
- Kind: measurement in guests on the two target kernels, and benchmarks on a workstation
- Kernel: 6.8.0-151 with cgroup v2 and 5.4.0-216 with cgroup v1, each an Ubuntu guest of 2 processors and 4 GiB under KVM;
  the workstation runs 6.17 with cgroup v2 and 32 processors, and was not idle
- Go: 1.26.8, linux/amd64
- Builds: before is the revision `bafa615`, which opens the files of a level anew at every sample;
  after is the tag `exp/2026-12-06-kept-files`, measured at its first commit `5c7bd6b`,
  whose second commit changes tests and comments only
- Not measured: a container with a CPU limit, more than one guard in a cgroup, an interval other than 100 ms,
  a hierarchy with many descendants,
  and for how long a kept descriptor of `tasks` stays behind when the file is not opened anew

## Question

A sample opens each file of a level, reads it and closes it.
On a workstation, kept descriptors read with `pread` halved the time of the reads
([report](2026-12-06-sample-system-calls-and-guard-layout.md)).
Does a guard that keeps the files open cost less processor time on a target kernel,
and what does a kept descriptor read once its cgroup is removed or a process is moved?

## Method

The after build keeps, for each level, the descriptors whose mount the resolution checked:
the limit, the usage and `memory.stat`, on cgroup v1 `memory.use_hierarchy`,
and `cgroup.controllers` of a cgroup v2 level without the memory controller.
Each read starts at offset 0.
`tasks` of cgroup v1, `/proc/self/cgroup` and `/proc/meminfo` are opened anew as before.

The cost is that of `kerneltest/probe/guard` in the mode `idle`:
one guard at 100 ms and nothing else in the process, for 30 s, the processor time read from `getrusage`.
It ran in two places in the 6.8 guest:
in a container of Docker limited to 2 GiB, where the guard read one level,
and in a transient scope of systemd limited to 2 GiB, where it read two.
In each place a run was: the control with two tickers, the before build twice,
four pairs of before then after, and the control again.
The whole of it was done twice.
Plan 023 set the condition before the first run:
in the container the guard's time less the control's is lower by a tenth or more at the median of the four pairs,
and by more than the two first runs of the before build differ.
The rule for the second run was written before it was read:
the kept files stay unless its median falls under a tenth or one of its pairs goes the other way.

The load of the host was logged every 10 s beside both runs:
its one-minute load stayed between 1.2 and 1.9, and its pressure on the processor read 0.00 in all 146 lines.
Every guard ended healthy with no failed sample.

What a kept descriptor reads was probed by a script, as root on the node of each guest:
it makes a cgroup, opens its files, and reads each with `pread` at offset 0 and again at the end of what it read,
then after a write to the limit, after a process is moved in and out, and after the cgroup is removed.

`vm.sh resolve` and `vm.sh guard rename` ran with the after build on both kernels.
The system calls of a sample were counted with `strace -c` over `BenchmarkSampleLive` on the workstation,
as the difference between 4000 and 2000 samples.
The benchmarks of the after build ran there alone:
the figures of the before build are those of the earlier report, not of runs taken in turn with it.

## Results

### The cost of a guard on 6.8

Processor time for each interval of 100 ms, in µs.

| Place | Run | Control, first and last | Before, alone | Pairs, before and after | Median saved |
|---|---|---|---|---|---|
| Container, one level | 1 | 116.9, 87.5 | 263.3, 237.7 | 264.0 208.2, 268.5 238.3, 259.0 232.9, 255.0 228.4 | 28.4 |
| Container, one level | 2 | 116.7, 92.7 | 242.5, 249.2 | 229.4 223.5, 214.1 261.1, 260.1 228.1, 237.7 257.6 | -7.0 |
| Scope, two levels | 1 | 90.4, 88.4 | 269.9, 221.0 | 264.6 257.9, 270.0 246.3, 269.1 254.6, 248.6 249.9 | 10.6 |
| Scope, two levels | 2 | 107.6, 87.2 | 273.6, 270.2 | 228.9 266.7, 251.1 243.0, 261.5 234.3, 255.1 225.4 | 17.7 |

In the container the first run met the condition:
every pair was lower with the files kept,
by 16% to 20% of the guard's time less the control's at the median, whichever of the two controls is taken away,
and the median of 28.4 µs was above the 25.6 µs between the two first runs of the before build.
The second run did not: two of its four pairs were higher with the files kept.

Over both runs the before build took 214 to 269 µs in the container, 248 µs at the mean of 12 runs,
and the after build 208 to 261 µs, 235 µs at the mean of 8.
In the scope the before build took 221 to 274 µs, 257 µs at the mean,
and the after build 225 to 267 µs, 247 µs at the mean.
Runs of one build differ by up to 55 µs; the means of the two builds differ by 10 to 14 µs.
The control, which only wakes two goroutines every 100 ms, took 87 to 117 µs.

### One sample on a workstation

| | Before | After |
|---|---|---|
| Warm sample, three levels | 26.8 µs | 18.6 µs |
| Cold sample, three levels | 169 µs | 143 µs |
| Allocated by a sample | 465 B in 17 | 320 B in 8 |
| System calls of a sample | 45 | 27 |

The 27 are 18 `pread`, two for each of nine files,
and the opens, reads and closes of the three paths that are opened anew.

### What a kept descriptor reads

On both kernels, for every file probed
(`memory.max`, `memory.current`, `memory.stat` and `cgroup.controllers` on 6.8;
`memory.limit_in_bytes`, `memory.usage_in_bytes`, `memory.stat`, `memory.use_hierarchy` and `tasks` on 5.4):

- A `pread` at offset 0 returned the whole file, and one at the end of that returned 0 bytes.
- After a write to the limit, the next `pread` at offset 0 returned the new limit.
- After the cgroup was removed, every `pread` failed with `ENODEV`.

The list of processes differed between the kernels.
On 6.8 a kept descriptor of `cgroup.procs` showed a process moved in, and one moved out, at the first read after the move.
On 5.4 a kept descriptor of `tasks` did not list a process at the first read after it was moved in,
and still listed it at the first read after it was moved out;
`tasks` opened anew was right both times, and the kept descriptor was right at the read 100 ms later, after that open.
Read through the kept descriptor alone, with no open between the reads,
it did not list the process at the first read after the move in;
the probe does not show how long it stays behind then.

### The checks of the resolution

With the after build `vm.sh resolve` gave 106 lines of `OK` on 6.8 and 96 on 5.4,
as with the build before, and none of `FAIL`.
`vm.sh guard rename` ended healthy on both, with the limit of the new cgroup in the total.
On 6.8 the path in `/proc/self/cgroup` changes on the way, so that run shows the resolution by the path;
that a kept file of a removed cgroup fails its read is shown by the probe above.

## Reading

Keeping the files open takes 18 of 45 system calls out of a sample and about a third off the time of a warm one.
In the processor time of a whole guard on 6.8 that does not show:
the builds differ by a tenth or less of the guard's time less the control's at the mean,
and two runs of one build differ by more.
Most of what a guard costs at 100 ms is not the opens and closes:
two goroutines that wake and do nothing take a third to a half of it.
By the condition of plan 023 the kept files are not adopted.
Runs of 30 s cannot size a saving this small, and the two-level case is no clearer than the one-level case,
where it should save more; a longer or larger measurement was not made.

Two findings stand apart from the cost.
A kept descriptor of a file of a removed cgroup fails with `ENODEV` on both kernels,
where the design said it still reads.
And `tasks` of cgroup v1 through a kept descriptor did not show a move at the first read after it,
and was right once the file had been opened anew,
so a guard that keeps files open must still open `tasks` anew.
