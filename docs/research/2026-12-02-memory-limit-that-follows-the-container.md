# A Go memory limit that follows the room of the container

- Date: 2026-12-02
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library of `9327bd9`; the probe of `exp/2026-12-02-following-limit` (`f1c2afd`),
  and of `exp/2026-12-02-following-limit-reserve` (`8efe5ff`) for the cells with reservations

## Question

With several processes in one cgroup the fixed Go memory limits add up to more than the container holds.
A share of the limit for each process bounds them, but needs the number of processes to be known.
Does a limit that each process sets at every sample, to what its runtime holds plus the room of the cgroup,
lower the kills of the first consumer's configuration, and what does it cost a process that holds a large live heap?
And does that configuration live when it calls `Reclaim` after a refusal, which plan 009 left unmeasured?

## Method

`kerneltest/guest/vm.sh oom` on each guest; each run is the probe in a new transient systemd scope with a memory limit.
The interval is 100 ms and `GOMEMLIMIT` starts at 90% of the limit in every process.

### The arms

- **fixed.**
  `GOMEMLIMIT` stays at 90% of the limit; the margin is 20% of the total.
- **follow.**
  The variant, in the probe:
  at each sample the process calls `debug.SetMemoryLimit` with what its runtime holds plus the room of the tightest cgroup level,
  less the margin, never above the fixed limit.
  A floor keeps the limit at the live heap and what is not heap, with a tenth of the live heap on top.
  A breaker puts the fixed limit back for 5 s once the collector took more than a quarter of the processors over 5 s.
  A change of under a hundredth of the total is not set.
- **wide.**
  The control for the margin: the fixed limit with a margin of 40%.
  Under the variant the guard subtracts its margin from a limit that already has it subtracted,
  so the guard's budget is the room of the cgroup less two margins.
- **reserve.**
  The fixed limit, with `TryReserve` in place of `CanAllocate`.

### The cells

- **Holder.**
  In 1 GiB, one process holds 512 MiB of pointers and makes and drops buffers of 1 MiB at 5 MiB a second,
  asking `CanAllocate` for each;
  a second grows a queue of 64 KiB pieces at 20 MiB a second,
  drops a tenth of it when its level is not normal and calls `Reclaim`.
  120 s, under 30% of a processor and under one, 3 runs an arm.
- **Shedding.**
  Plan 009's three processes that shed by the level and call `Reclaim`,
  90 s under one processor, 3 runs, fixed and follow.
- **Consumer.**
  The first consumer's burst of plan 009: in 256 MiB, processes with 4 goroutines each
  that ask for 16 to 32 MiB, hold it for 100 ms and drop it, for 5 s, asking with `CanAllocate` alone.
  Two processes, three, and two with a third that starts 2 s in.
  Each with and without a call to `Reclaim` after a refusal, one caller at a time and no sooner than `Reclaim` said.
  20 runs a cell, in all four arms.

## Result

### Beside a process that holds a large live heap

No run was killed.
Each figure is the range of 3 runs, 5.4 then 6.8.

Under 30% of a processor:

| | fixed | wide | follow |
|---|---|---|---|
| Holder's throughput, of 5 MiB/s | 5.0; 5.0 | 0; 0 | 0.4 to 2.3; 1.1 to 1.4 |
| Holder's requests refused, of about 800 | 0; 0 | 793 to 805; 799 to 803 | 422 to 732; 572 to 632 |
| Queue's pieces refused | 0; 0 | 0; 0 | 6 781 to 10 996; 7 840 to 11 520 |
| Queue's largest size, MiB | 141 to 143; 141 to 143 | 42 to 56; 51 to 58 | 275 to 316; 344 to 373 |
| Queue's level critical | never | never | in every run |
| Holder's collector, s of processor time | 5.2 to 6.4; 5.3 to 5.8 | 2.6 to 3.1; 2.6 to 3.2 | 3.3 to 7.2; 4.4 to 5.5 |
| The scope's processor time, s | 6.4 to 6.7; 5.8 to 5.9 | 6.0 to 6.1; 5.2 to 5.5 | 3.7 to 5.9; 3.7 to 4.5 |
| The breaker opened | — | — | 4 to 10 times; 5 to 7 |
| Holder's limit after the first 10 s, widest swing | none | none | 245 to 337 MiB; 337 MiB |

Under one processor:

| | fixed | wide | follow |
|---|---|---|---|
| Holder's throughput, of 5 MiB/s | 5.0; 5.0 | 0; 0 | 4.7 to 5.0; 4.8 to 5.0 |
| Holder's requests refused | 0; 0 | 797 to 803; 793 to 801 | 0 to 43; 4 to 33 |
| Queue's pieces refused | 0; 0 | 0; 0 | 0; 0 |
| Queue's largest size, MiB | 144 to 146; 145 to 146 | 23 to 26; 20 to 22 | 24 to 27; 20 to 21 |
| Holder's collector, s of processor time | 1.8 to 2.0; 1.8 to 1.9 | 0.8 to 0.9; 0.8 to 1.0 | 5.3 to 5.4; 5.4 |
| Holder's collections, and the guard's calls among them | 13 to 14, 8; 14, 8 | 9 to 10, 3; 9, 3 | 30 to 31, 24 to 25; 31, 25 |
| The scope's processor time, s | 6.6 to 6.8; 6.0 to 6.1 | 6.1 to 6.4; 5.3 to 5.6 | 10.9 to 11.1; 10.3 to 10.4 |
| Holder's limit after the first 10 s, widest swing | none | none | 0 to 22 MiB; 0 to 22 MiB |

What the lines printed each second show, in one run of each on 6.8:

- Under the variant the guard's budget is the room of the cgroup less two margins, 410 MiB,
  the same number in both processes.
  Beside a holder of about 570 MiB that leaves 14 to 44 MiB while the queue stays at 24 MiB,
  which it does with one processor.
- Under 30% of a processor the queue passed 60 MiB within 6 s and the budget turned negative.
  After the first 10 s it was negative in 57% to 93% of the lines of the holder and 63% to 99% of the queue's:
  both processes were refused.
  Why the queue, refused, still grew to 275 to 373 MiB was not found.
- The breaker opened on the holder and put its limit back to 921 MiB, from as low as 584 MiB, the floor.
  Its bound is a quarter of 0.3 processors over 5 s, 0.375 s,
  and one collection of the holder takes 0.4 to 0.5 s under the fixed limit, 5.2 to 6.4 s in 13:
  an opening says that one collection fell in the 5 s, not that the collector ran back to back.
  The collector's processor time is that of the fixed limit in 5 of 6 runs, and 7.2 s in one on 5.4.
- With one processor the runtime's own collections are as many as under the fixed limit, 6.
  The collector's time tripled because the guard called `debug.FreeOSMemory` 24 to 25 times against 8:
  the room is short of the garbage the guard estimates at nearly every sample,
  and nearly every call helped, so their gap never grew.
- The wide control refuses the holder everything: its fixed limit less 40% of the total is under what it holds.
- In one run of the variant under one processor, on 5.4, the queue's level turned critical once, 9.7 s in.

The windows of these runs hold no steal time above 10 ms, and the host's load stayed under 8.

### Three processes that shed

No run was killed and no piece was refused, under either limit.

| | fixed | follow |
|---|---|---|
| The scope's processor time, s | 7.1 to 7.3; 6.2 to 6.3 | 7.3; 6.4 to 6.6 |
| The level first low, s | 12.8; 12.8 | 9.3 to 9.4; 9.3 to 9.4 |
| Largest queue of the fastest process, MiB | 512 to 539; 540 to 543 | 381 to 410; 406 to 418 |
| A limit after the first 10 s, widest swing | none | 55 to 83 MiB; 50 to 72 MiB |

### The first consumer's burst

Runs killed, of 20, on 5.4 and on 6.8.

| Processes | `Reclaim` after a refusal | fixed | wide | follow | reserve |
|---|---|---|---|---|---|
| Two | no | 5; 2 | 0; 0 | 2; 4 | 1; 0 |
| Two | yes | 20; 20 | 17; 17 | 17; 18 | 8; 10 |
| Three | no | 20; 20 | 19; 20 | 20; 20 | 20; 20 |
| Three | yes | 20; 20 | 20; 20 | 20; 20 | 20; 20 |
| Two and a third 2 s in | no | 6; 5 | 0; 0 | 4; 2 | 2; 3 |
| Two and a third 2 s in | yes | 20; 20 | 20; 20 | 20; 20 | 19; 19 |

- Without `Reclaim` a run that lived admitted 8 requests in its 5 s at the median, in every arm:
  4 in each process at the start, and then nearly none.
  The summaries show no call of the guard and 2 collections in a process.
  That fits the dropped cache of plan 007,
  buffers that were live at the last collection and are found by the net after 30 s;
  the cell is too short to show what happens then.
- With `Reclaim` a run that lived admitted 195 to 211 requests asking alone, in 11 runs, and 216 to 239 reserving, in 24,
  at 910 to 1 150 MiB a second between the processes.
  None of the 11 is under the fixed limit, where every run was killed: 6 are under the wide margin and 5 under the variant.
  In 9 of them a process made 42 to 48 calls to return memory and nearly all were ones `Reclaim` asked for.
  In the other 2, both under the variant, one process collected 281 to 301 times in 5 s and admitted 7 to 23 requests,
  and the other made 29 to 30 calls of which `Reclaim` asked for 9 to 15.
- On 6.8, where a kill ends the run,
  the time from one run's start to the next gives the life of a killed run with `Reclaim`:
  0.1 to 0.6 s under the fixed limit, 0.7 to 4.9 s under the wide margin,
  0.2 to 3.3 s under the variant, 0.5 to 3.8 s reserving.
  On 5.4 the process that was not killed runs on, so the time is not seen.
- The variant set its limit 58 to 688 times in a cell;
  the floor held it in up to 130 samples of a run and the breaker never opened.

### What a call to set the limit costs

Over all cells, a call to `debug.SetMemoryLimit` took under 1 µs on average and 82 µs at most.

## Conclusion

- The limit that follows does not lower the kills of the first consumer's burst:
  2 to 4 of 20 against 2 to 5 with two processes, 2 to 4 against 5 to 6 with a third that starts late,
  and 20 of 20 with three, as under the fixed limit.
- Beside a process that holds a large live heap it is worse than the fixed limit on both kernels.
  Under 30% of a processor the holder got 8% to 46% of its throughput,
  and the queue was refused thousands of times and turned critical,
  where under the fixed limit nothing was refused.
  Under one processor the scope took 63% to 72% more processor time.
- The cause is in how the variant meets the guard, not in the collector:
  the guard's budget becomes the room less two margins in every process,
  and the guard's own calls to return memory go on while each of them helps.
- A call to `Reclaim` after a refusal does not keep the first consumer's burst alive.
  Asking alone, every run was killed, on 6.8 within 0.6 s.
  Reserving, 8 to 10 of 20 were killed with two processes and 19 of 20 with a third.
  That reserving halves the kills fits callers that pass together against the same number,
  once `Reclaim` has made the room;
  what kills the rest was not found.
- Without `Reclaim` the same burst lives by doing nearly nothing after its first requests.
- Three such processes are killed in every arm: 12 requests of up to 32 MiB at once are more than 256 MiB holds.
- The three processes that shed by the level and call `Reclaim` were not killed and not refused under either limit:
  what was found is about large requests made together, not about `Reclaim` after shedding.

## Limits

- The arm with a share of the limit for each process was not run:
  it needs the number of processes, which is the case this plan is about.
- The variant was run with its margin subtracted;
  the same without, where the guard would subtract one margin, was not run.
- `GOMAXPROCS` was printed by the probe but not kept in the result files,
  so whether the collector's own limit on its processor time holds under a quota is not answered.
- The consumer's cells last 5 s, and the three-process cell is killed in every arm, so it compares nothing.
- The life of a killed run is read from the start of the next, and includes the harness's turnaround.
- The kills with `Reclaim` were not run on the library before plan 011, which changed what holds `Reclaim` back.
  A call in these heaps is short, so 20 times its length is under one interval by either rule:
  that is reasoning, not a measurement, and plan 013 runs it first.
- 3 runs a cell for the holder and the shedding.
