# A pressure level and a call to reclaim: lead time, recovery and cost

- Date: 2026-11-30 and 2026-12-01
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the builds in the table under Method

Superseded in part: a queue dropped from its oldest end does not lie between the two cases under Limits.
`Reclaim` reported all of it where the queue had been allocated alone,
and none of it where an object that stays live had been allocated after each of its nodes,
as [2026-12-04-what-is-seen-after-a-drop.md](2026-12-04-what-is-seen-after-a-drop.md) measures.

## Question

Plan 009 builds a pressure level and a call to reclaim, requirements 12 and 13 of the specification.
How long before the first refused request does the level turn low?
After a process drops memory and calls `Reclaim`, does the next sample report the room,
and how long does the call hold its caller?
With several processes in one cgroup, which of them shed and how much,
under a fixed threshold and under a rule that puts the largest process at low first?
What do the guards cost in the design envelope's normal case and stress test, over any 10 s?
Are the runs that were never killed still never killed,
and how often is the first consumer's configuration killed?

## Method

`kerneltest/guest/vm.sh oom` on each guest; each run is the probe in a new transient systemd scope with a memory limit.
Unless a cell says otherwise the interval is 100 ms, the margin 20% of the total,
the level low under 10% of the total and its hysteresis 2%.

### The builds

| Build | Tag | Commit | What it is |
|---|---|---|---|
| fixed | `exp/2026-11-30-level-and-reclaim` | `5f8d299` | The level and `Reclaim` as plan 009 describes them. The level low when the budget is under 10% of the total. |
| fixed, second | `exp/2026-11-30-level-and-reclaim-rerun` | `a63bc7a` | The same library. The probe writes each small object it makes, and a cost cell asks for 2 to 4 GiB. |
| fixed, third | `exp/2026-11-30-level-and-reclaim-consumer` | `0ee94bd` | The same library. The consumer part gains the cells with a share of the limit each. |
| share | `exp/2026-11-30-level-share` | `4159d61` | The level low when the budget is under a fifth of what the process's own Go runtime uses. Built to be measured, not merged. |

The first runs of the reclaim and cost cells are not reported.
The probe did not write the small objects it made, so the cgroup was not charged for all of them.
A cost cell asked for 512 MiB to 1 GiB, which the budget of a scope of 1 GiB can hold
while the other processes have not yet filled their heaps:
4 of those runs were killed, 2 of 3 in one cell with room on each kernel,
and 3 processes that lived reported one admission each.
In the second build, where a request is 2 to 4 GiB, no request was admitted and no run killed, in 24 runs on each kernel.

### The cells

- **Lead.** One process in 1 GiB keeps what it makes, 10, 50 or 200 MiB a second in pieces of 64 KiB or 1 MiB,
  and asks `CanAllocate` for each piece. 5 runs.
  The time from the first sample with the level low to the first refused piece.
- **Reclaim.** One process in 1 GiB keeps 128 MiB, as bytes or as a list of nodes of 64 bytes,
  and beside it 192 MiB that it drops after a collection has seen it live:
  buffers of 1 MiB, a run of nodes of 64 bytes, or every other one of twice as many nodes.
  It calls `Reclaim`, and again after the time `Reclaim` says while that did not collect.
  Then it makes the dropped amount again.
  Run with one processor and with 30% of one, 5 runs each.
  A last cell drops 256 MiB as every other node, which leaves the level critical before the drop.
- **Shedding.** Three processes in 1 GiB and one processor grow queues of 64 KiB pieces by 40, 10 and 5 MiB a second for 90 s,
  asking `CanAllocate` for each piece.
  One way a process drops the oldest tenth of its queue when a piece is refused.
  The other way it drops that tenth whenever the level is not normal, at most once an interval, and calls `Reclaim`.
  5 runs under each build.
- **Cost.** The stress test: 10 processes in 1 GiB under 30% of one processor, sampling every 500 ms.
  The normal case: 3 processes in 1 GiB under one processor, sampling every 100 ms.
  Each process keeps a list of nodes for the whole run and asks `CanAllocate` ten times a second for a size that no budget holds,
  so every heap is all live and nothing is admitted.
  Short of room the processes keep 800 MiB between them in the stress test and 768 MiB in the normal case;
  with room they keep 480 MiB.
  The control is the same processes without a guard, which do not ask.
  120 s, 3 runs; the processor time of the scope in each 10 s, the first 10 s left out because the heaps are made in it.
  The guards' share is the time with guards less the median without, over the CPU limit.
- **Consumer.** Two processes in one scope of 256 MiB, each with its own guard and 4 goroutines
  that ask for 16 to 32 MiB, hold it for 100 ms and drop it, for 5 s.
  As the first consumer runs: `GOMEMLIMIT` at 90% of the limit in each process, the default margin,
  and `CanAllocate` alone, with nothing reserved.
  Beside it the same with `TryReserve`, and both again with what the README advises for several processes,
  `GOMEMLIMIT` at 40% of the limit each and a margin of 5%.
  20 runs; the two cells at 90% were run at the first build and again at the third, 40 runs.
  The harness prints the summary of one process of the pair.
- **Two processes.**
  The part of the kill-rate report of 2026-11-28 at the third build, 20 runs:
  the same pair with `GOMEMLIMIT` unset, with no guard and with `TryReserve`, and with the shares.
- **Gate.** The 18 enforced cells of the burst, retained growth and free heap in pieces
  that plan 007 ran 59 times without a kill, 20 runs each, stopped at a first kill.

## Result

The kernels agree except where a table has a row for each.

### From the level low to the first refusal

Milliseconds, the median of 5 runs; the least and the most are within 101 ms of it in every cell.

| Rate, MiB/s | Piece | fixed, 5.4 | fixed, 6.8 | share, 5.4 | share, 6.8 |
|---|---|---|---|---|---|
| 10 | 64 KiB | 10 199 | 10 200 | 12 100 | 11 999 |
| 10 | 1 MiB | 10 300 | 10 200 | 11 999 | 11 899 |
| 50 | 64 KiB | 2 000 | 2 000 | 2 399 | 2 399 |
| 50 | 1 MiB | 1 999 | 1 999 | 2 300 | 2 300 |
| 200 | 64 KiB | 499 | 499 | 600 | 599 |
| 200 | 1 MiB | 500 | 500 | 600 | 599 |

The time is the threshold divided by the rate, by construction:
102 MiB at the fixed threshold, and about 118 MiB under the share rule for a process alone,
a fifth of the 589 to 601 MiB it had queued.
The runs do not differ because the load is steady; they show that the level turns when the rule says it does.

### Reclaim after a drop

The second build; 5 runs in each cell, the least to the most.
192 MiB are dropped beside 128 MiB kept, except in the last row.

| Kept | Dropped | Processors | Held its caller, ms, 5.4 | Held its caller, ms, 6.8 | Room gained, MiB | First call collected, of 5: 5.4, 6.8 |
|---|---|---|---|---|---|---|
| bytes | buffers of 1 MiB | 1 | 2 to 3 | 3 to 4 | 192 | 5, 5 |
| bytes | buffers of 1 MiB | 0.3 | 3 | 3 to 6 | 192 | 5, 5 |
| nodes | buffers of 1 MiB | 1 | 49 to 57 | 51 to 53 | 192 | 5, 5 |
| nodes | buffers of 1 MiB | 0.3 | 113 to 194 | 107 to 202 | 192 | 5, 5 |
| bytes | a run of nodes | 1 | 9 to 15 | 10 to 17 | 225 | 5, 5 |
| bytes | a run of nodes | 0.3 | 10 to 12 | 11 to 15 | 225 | 5, 5 |
| bytes | every other node | 1 | 29 to 35 | 29 to 43 | 0 | 3, 1 |
| bytes | every other node | 0.3 | 119 to 204 | 115 to 199 | 0 | 0, 0 |
| bytes | every other node, 256 MiB, level critical | 0.3 | 181 to 252 | 127 to 286 | 0 | 0, 0 |

- Where whole pages were dropped, one call reported all of it:
  the sample it returned had 192 MiB more room, or 225 MiB for the nodes with the slice that held them.
  The cgroup's usage fell by 192 MiB for the buffers and by 256 MiB or more for the nodes.
- The call holds its caller for one collection, so the time follows what the collector has to mark:
  a few milliseconds beside bytes, about 50 ms beside 128 MiB of nodes on one processor,
  and 107 to 202 ms beside them under 30% of one.
- After every other node was dropped the guard reported no more room: 123 MiB available before and after.
  The cgroup's usage went from 588 to 688 MiB to 588 to 589 MiB, and what it fell by was free heap the guard already counted as room;
  each page of nodes still holds a live one, so the runtime returns none of them.
  Making the dropped nodes again left the usage at 588 to 589 MiB, so the runtime did reuse the slots.
  The room is there for objects of that size, and neither the guard nor the kernel can see it.
- In the last row the level was critical before the drop and after the call, with the available amount at -26 or -27 MiB both times.
  The usage fell from 792 to 822 MiB to 740 to 742 MiB, which is free heap the guard already counted as room.
- In the cells with every other node the first call was refused in 6 of 10 runs with one processor and in all 20 under 30%.
  Making the nodes leaves free heap that the guard's rule counts as garbage, so the guard had made its own call just before,
  and `Reclaim` keeps the gap of 20 times that call.
  The caller waited the time `Reclaim` gave and the second call collected.
  A call that collected returned 29 ms to 5.1 s after the drop with one processor, and 3.5 to 8.5 s after it under 30%.
  In the other cells no call was refused.

### Three processes that shed

The median of 5 runs, with the least and the most; process 1 grows by 40 MiB a second, 2 by 10 and 3 by 5.
In no run was a process killed.

| | On a refusal, fixed | By the level, fixed | By the level, share |
|---|---|---|---|
| Refused pieces, each process, 6.8 | 843 to 911 (784 to 1 624) | 0 | 0 |
| Refused pieces, each process, 5.4 | 756 to 832 (648 to 2 157) | 0 | 0 |
| Level critical | at 14.7 s in every run | never | never |
| Level first low, s: process 1, 2, 3 | 12.8, 12.8, 12.8 | 12.8, 12.8, 12.8 to 16.0 | 12.8, 29.0 to 30.1, 47.4 to 51.2 |
| Times shed: process 1, 2, 3, 6.8 | 400, 332, 297 | 61, 61, 55 | 112, 25, 9 |
| Times shed: process 1, 2, 3, 5.4 | 400, 333, 298 | 66, 65, 52 | 113, 25, 8 |
| MiB shed: process 1, 2, 3, 6.8 | 2 987, 715, 338 | 3 131, 776, 381 | 3 348, 653, 221 |
| MiB shed: process 1, 2, 3, 5.4 | 2 980, 718, 342 | 3 158, 779, 374 | 3 350, 650, 202 |
| MiB queued at the end: process 1, 2, 3, 6.8 | 555, 129, 59 | 468, 123, 68 | 251, 246, 228 |
| MiB queued at the end: process 1, 2, 3, 5.4 | 567, 133, 60 | 441, 120, 75 | 249, 249, 247 |
| `Reclaim` that collected, of the calls in 5 runs, 6.8 | — | 869 of 874 | 733 of 733 |
| `Reclaim` that collected, of the calls in 5 runs, 5.4 | — | 886 of 888 | 730 of 732 |
| Processor time of the scope in 90 s, s, 6.8 | 5.72 (5.46 to 5.74) | 6.11 (6.08 to 6.16) | 6.13 (6.12 to 6.17) |
| Processor time of the scope in 90 s, s, 5.4 | 6.72 (6.19 to 6.83) | 7.26 (7.14 to 7.34) | 7.21 (7.11 to 7.23) |
| Most processor time in 10 s, ms, 6.8 | 657 | 702 | 716 |
| Most processor time in 10 s, ms, 5.4 | 781 | 841 | 829 |

- A process that sheds by the level is never refused and the level never turns critical, under either rule.
- Under the fixed threshold the three shed at the same time and about as often,
  so each keeps a queue in proportion to its rate.
- Under the share rule the largest sheds alone for 16 s, then the second, then the third,
  and the three end with queues of the same size, about 250 MiB.
- Shedding by the level with a call to `Reclaim` each time took 7% to 8% more processor time than shedding on a refusal,
  0.4 to 0.5 s in 90 s, and the costliest 10 s was 0.5% to 0.6% of a processor higher.
  The collections it asks for replace the guard's own: a process that shed on a refusal saw 8 to 27 of those in a run.

### What the guards cost

The second build.
No run was killed and no request admitted.
Milliseconds of processor time in 10 s: the median of the 33 windows, and the costliest window and the mean of each run.

| Cell | Kernel | Guards: median | Guards: costliest | Guards: mean | None: median | None: costliest |
|---|---|---|---|---|---|---|
| stress, with room | 6.8 | 127 | 129 to 154 | 124 to 129 | 80 | 84 to 91 |
| stress, with room | 5.4 | 154 | 160 to 208 | 151 to 162 | 94 | 98 to 99 |
| stress, short of room | 6.8 | 126 | 532 to 541 | 229 to 234 | 82 | 87 to 90 |
| stress, short of room | 5.4 | 163 | 567 to 578 | 256 to 268 | 94 | 98 to 104 |
| normal, with room | 6.8 | 98 | 104 to 107 | 97 to 99 | 32 | 33 |
| normal, with room | 5.4 | 119 | 127 to 201 | 119 to 124 | 36 | 36 to 39 |
| normal, short of room | 6.8 | 101 | 461 to 478 | 194 to 200 | 30 | 30 to 34 |
| normal, short of room | 5.4 | 121 | 473 to 510 | 211 to 221 | 36 | 36 to 40 |

The guards' share of the CPU limit, 3 000 ms in 10 s in the stress test and 10 000 ms in the normal case:

| Cell | Aim | Median window, 5.4, 6.8 | Costliest window, 5.4 | Costliest window, 6.8 | Mean over 110 s, 5.4 | Mean over 110 s, 6.8 |
|---|---|---|---|---|---|---|
| stress, with room | 5% | 2.0%, 1.6% | 2.2% to 3.8% | 1.6% to 2.5% | 1.9% to 2.3% | 1.5% to 1.6% |
| stress, short of room | 5% | 2.3%, 1.5% | 15.8% to 16.1% | 15.0% to 15.3% | 5.4% to 5.8% | 4.9% to 5.1% |
| normal, with room | 2% | 0.8%, 0.7% | 0.9% to 1.7% | 0.7% to 0.8% | 0.8% to 0.9% | 0.7% |
| normal, short of room | 2% | 0.9%, 0.7% | 4.4% to 4.7% | 4.3% to 4.5% | about 1.8% | 1.6% to 1.7% |

- With room the guards make no call, and sampling with ten questions a second stays under the aim in every window.
- Short of room each guard calls `debug.FreeOSMemory` by the rule of 30 s: 3 or 4 calls a process in 120 s,
  36 to 39 in a run of the stress test and 11 or 12 in a run of the normal case, each a collection of a heap that is all live.
  The collections of a run rose from 41 to 47 to 78 to 82 in the stress test.
- The processes start together and the jitter is at most 3 s, so their calls fall in the same 10 s:
  the windows that end at 40 s, 70 s and 100 s carry them, and the windows between cost what a window with room costs.
  In the stress test the window at 100 s is already spread over two.
- Over any 10 s, as the criterion reads, the aim is missed by three times in the stress test and by more than twice in the normal case.
  Averaged over the run the normal case is under its aim; the stress test is at it on 6.8 and over it on 5.4.
- Periods throttled in the 110 s, of about 1 080: 16 to 32 with guards in the stress test short of room, none without;
  at most 2 in the normal case short of room; none in any cell with room.
- The longest pause of a collection in a run does not separate the guards from none.
  In the stress test it was 0.1 to 0.4 s with guards and 0.1 to 0.5 s without;
  in the normal case 2 to 67 ms with guards and 2 to 59 ms without.

### Kills

None of the 18 enforced cells of the gate was killed in 20 runs each, on either kernel.

The two processes of the consumer cells, with the one-sided 95% bounds:

| `GOMEMLIMIT` each, margin | Asking by | Killed, 5.4 | Killed, 6.8 | Requests admitted in a run that lived: median, most |
|---|---|---|---|---|
| 90%, 20% | `CanAllocate` alone | 11 of 40, 16% to 41% | 10 of 40, 14% to 39% | 4, 4 |
| 90%, 20% | `TryReserve` | 4 of 40, 3.5% to 21% | 2 of 40, 0.9% to 15% | 4, 43 |
| 40%, 5% | `CanAllocate` alone | 0 of 20, up to 14% | 0 of 20, up to 14% | 20 to 22, 96 |
| 40%, 5% | `TryReserve` | 0 of 20, up to 14% | 0 of 20, up to 14% | 3, 14 |

The same pair with `GOMEMLIMIT` unset, of 20 runs at the third build:

| | Killed, 5.4 | Killed, 6.8 |
|---|---|---|
| No guard | 20 | 20 |
| `TryReserve`, the default margin | 1, 0.3% to 22% | 0, up to 14% |
| `TryReserve`, 40% each and a margin of 5% | 0, up to 14% | 0, up to 14% |

Under the rule measured in [2026-11-28-spare-memory-under-retained-growth.md](2026-11-28-spare-memory-under-retained-growth.md)
the guarded pair was killed in 24 of 50 runs on 5.4 and 3 of 50 on 6.8.
Here too a run that lived admitted 4 requests at the median, of about 1 870.

- At 90% each, asking without reserving was killed in about a quarter of the runs on both kernels:
  21 of 80 together, 18% to 36%, against 6 of 80 with reservations, 3.3% to 14%.
  The kernels do not differ by more than the bounds.
- A run at 90% that lived did so by refusing.
  The process asked about 1 870 times in 5 s and admitted 4 requests in every such run without reservations, its first burst.
  At its first refusals the scope bound, with nothing held and 176 to 225 MiB in use.
  In the whole run the runtime completed 2 collections at the median and the guard made no call, 1 at most:
  the burst was live at the last collection and dropped after it, so the guard's rule sees no garbage,
  and the rule of 30 s is longer than the run.
  This is the gap plan 007 left, a cache dropped after the last collection.
  So 21 of 80 is the kill rate of a pair that refuses nearly everything.
  A consumer that sheds and calls `Reclaim` would admit more; how often it is killed was not measured.
- With a share each and no reservations, none of 40 runs was killed, up to 7.2%; nor of 40 with reservations.
  Without them the Go runtime layer bound at the first refusals, with 167 to 233 MiB in use in the scope;
  the process admitted 20 to 22 requests at the median, with 28 to 36 collections and 4 calls of the guard.
  With them it admitted 3 and completed 2 collections at the median,
  and at its first refusals 70 to 73 MiB of its budget of 85 MiB were held at the median.
  What refused the rest of its run was not looked at.
  Either way most of about 1 700 to 1 900 requests were refused.

## Conclusion

1. The level turns low where its rule says, and under steady growth that is the threshold divided by the rate before the first refusal:
   with the defaults in 1 GiB, 10 s at 10 MiB a second, 2 s at 50 and 0.5 s at 200.
2. A process that sheds when the level is not normal and calls `Reclaim` is never refused, and the level never turns critical;
   each process that sheds on a refusal is refused 650 to 2 150 times in 90 s.
   The price is 7% to 8% more processor time.
3. Either rule for who sheds first works.
   Under the fixed threshold all processes shed together and keep queues in proportion to their rates;
   under the share rule the largest sheds first and the queues end equal.
4. `Reclaim` reports the room in one call when whole pages were dropped.
   It holds its caller for one collection: about 50 ms beside 128 MiB of pointers on one processor,
   0.1 to 0.2 s under 30% of one.
5. After small objects dropped among live ones it reports nothing, although the runtime reuses the slots.
   A caller cannot learn from the guard that such a drop worked.
6. `Reclaim` is refused while the guard's own last call is less than 20 times its length ago.
   After a call over a large heap under 30% of a processor the caller waited 3.5 to 8.5 s.
   In the shedding cells 9 of 3 227 calls were refused.
7. With room the guards cost 0.7% to 0.8% of the CPU limit in the normal case and 1.6% to 2.0% in the stress test, at the median window.
   Short of room over heaps that are all live, the costliest 10 s misses the aim:
   15% to 16% against 5% in the stress test, and 4.3% to 4.7% against 2% in the normal case.
   The cause is the rule of 30 s falling in the same 10 s for every process that started together;
   averaged over 110 s the cost is 4.9% to 5.8% and 1.6% to 1.9%.
8. No enforced cell of the gate was killed.
9. The first consumer's configuration, 90% each without reservations, was killed in 21 of 80 runs,
   and with reservations in 6 of 80.
   With a share of 40% each and a margin of 5%, none of 40 was killed without reservations and none of 40 with them.
   In every one of these cells a process that lives refuses nearly all it is asked.
   At 90% that is because nothing collects what it dropped; these processes never call `Reclaim`,
   and the kill rate of a pair that does was not measured.

## Limits

- The lead time was measured under steady growth only, where it is the threshold divided by the rate.
  A burst that takes more than the threshold inside one interval gets no lead; none was measured for the level.
- The level was not recorded in the burst cells, so whether a burst takes it from normal to critical in one sample was not seen.
  In the lead and shedding cells it never skipped low.
- The nodes the probe drops are held by a slice, not linked to each other as the plan describes the first consumer's queue;
  the nodes it keeps are linked.
- One process and one size of drop in the reclaim cells.
  A drop of every other node is the worst case for pages returned;
  a queue dropped from its oldest end lies between that and the run of nodes.
- Cost: 3 runs a cell.
  The processes start together, which puts every guard's calls in the same 10 s;
  processes started apart were not measured.
  The guards' share includes the ten questions a second, which the control does not ask.
  A call costs in proportion to the live heap, here 80 MiB a process in the stress test and 256 MiB in the normal case.
- Shedding: one mix of rates, 5 runs.
  The processor time is the scope's, the probe's own work included.
- The share build was measured for the lead time and the shedding only: no gate, no cost, no reclaim.
- `memory.high` read as a ceiling for the level, and a level computed without the free heap, were weighed and not built.
- The consumer cells were not run on `main`, whose probe cannot ask without reserving;
  they are compared with reservations at the same build.
  Their processes never call `Reclaim`: two processes at 90% each that shed and call it were not run.
- The first runs of the reclaim and cost cells are left out, as Method says.
