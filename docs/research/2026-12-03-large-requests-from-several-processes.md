# Large requests made at once by several processes

- Date: 2026-12-02 and 2026-12-03
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the library of `1df71bc`; the probe and the cells of the tags in the table under Method

Superseded in part: the length of a pause, and what brings the call that ends it,
by [2026-12-03-what-a-sample-allocates.md](2026-12-03-what-a-sample-allocates.md).

## Question

[Plan 010](../plans/010-memory-limit-that-follows-the-container.md) left the first consumer's burst unexplained
([report](2026-12-02-memory-limit-that-follows-the-container.md)):
two processes in one cgroup of 256 MiB, 4 goroutines in each asking for 16 to 32 MiB at once.
Reserving and calling `Reclaim` after a refusal, the pair was killed in 8 to 10 of 20 runs,
and what killed it was not found.
What had the processes admitted, and what had they read of the cgroup, at a kill?
Does the change of plan 011 to what holds `Reclaim` back matter to these kills?
What follows over a run long enough for the guard's own calls and the net?
And how small must the requests in flight be for the pair to live:
does the rule of the design hold,
that the margin has to cover what the other processes can admit before a guard's next sample?

## Method

`kerneltest/guest/vm.sh oom` on each guest;
each run is the probe in a new transient systemd scope with a memory limit of 256 MiB.
The interval is 100 ms, the margin the default of 20%, 51 MiB, and `GOMEMLIMIT` 90% of the limit in every process.

A process of the pair runs a number of goroutines.
Each asks for a buffer of between half the largest size and all of it, writes it, holds it 100 ms and drops it;
a refused request is asked again 10 ms later.

- **asking alone.**
  `CanAllocate`, which holds nothing.
- **reserving.**
  `TryReserve`; the reservation is released once the buffer is written.
- **with `Reclaim`.**
  After a refusal the process calls `Reclaim`, no sooner than the last call said.

With `-trace` the probe prints a line at each admission and at each return of `Reclaim`:
the time, the size, and what the guard's `Stats` gave just after,
the budget, what is reserved, and the limit and the working set of the tightest level.
After a kill the guest script prints the kernel's report of it.

| Cells | What they are | Runs | Tag |
|---|---|---|---|
| `reclaimpair` | the pair of 4 goroutines and 32 MiB, asking alone and reserving, with and without `Reclaim`, 5 s | 20 | `exp/2026-12-02-reclaim-pair` |
| the same | on the library before plan 011, `eeb33c3` | 20 | `exp/2026-12-02-reclaim-pair-before-011` |
| `reclaimtrace`, `reclaimone` | the pair traced; one process of 8 goroutines with `Reclaim`, traced | 20 | `exp/2026-12-02-large-requests-trace` |
| `pairsizes`, `pairlong` | 2 and 1 goroutines of 32 MiB, 4 of 8 MiB and of 2 MiB, 5 s; the first pair without `Reclaim` for 180 s | 20; 5 | `exp/2026-12-02-large-requests-sizes` |
| `pairheld`, `pairheldlong` | beside a third process that keeps 96 MiB live: 4 of 8 MiB, 2 and 4 of 32 MiB, 5 s; two cells for 180 s | 20; 5 | `exp/2026-12-02-large-requests-held` |
| `pairpause` | `pairlong` again, with the line each process prints every second | 5 | `exp/2026-12-03-large-requests-pause` |

The third process of `pairheld` allocates a tenth of a MiB a second, runs with `GOGC` at 5 and asks no guard.

The predictions for `pairsizes` and for `pairheld` were written into the plan and committed before those cells ran.
They give, for each cell, what the other process can have in flight as a share of the margin:
for a process that reserves that is the other process's goroutines times the largest request,
and for one that only asks it is every other goroutine's, those of its own process included.

A kill on 6.8 ends the run, since systemd stops the scope, so the last admission of a run is its life.
On 5.4 the other processes run on, and the life is the last admission of the process that was killed.

## Result

Kills are of 20 runs, on 5.4 and then on 6.8, unless said.

### Before and after plan 011

| The pair of 4 goroutines and 32 MiB | Before plan 011 | After | After, traced |
|---|---|---|---|
| asking alone | 7; 8 | 6; 4 | 5; 4 |
| asking alone, with `Reclaim` | 20; 20 | 20; 20 | 20; 20 |
| reserving | 2; 2 | 3; 2 | 5; 1 |
| reserving, with `Reclaim` | 6; 8 | 5; 10 | 10; 11 |

The change of plan 011 to what holds `Reclaim` back does not matter to these kills,
and neither does the tracing.
The same cell run three times differs by up to 6 of 20, so a difference of that size between two cells is not one.
The two processes of a run that lived called `Reclaim` 90 to 95 times in its 5 s,
and 87 to 94 of the calls collected, before and after.

### One process

One process with the pair's 8 goroutines, calling `Reclaim` after a refusal.

| | Kills | Refused | Admitted |
|---|---|---|---|
| reserving | 0; 0 | 1 836 to 2 020 | 172 to 193 |
| asking alone | 2; 2 | 1 199 to 1 687 | 201 to 255 |

Reserving, one process is not killed: its reservations bound what its goroutines admit together.
The kills of the reserving pair need the second process.
In the 4 kills of the process that asks alone it had admitted 127 to 229 MiB in the 50 ms before its last admission,
against a room of 32 to 118 MiB read at the first of them.

### What the pair had admitted at a kill

For each killed run of the traced pair:
what the processes admitted in the 50 ms before the last admission,
the room of the cgroup read at the first of those admissions,
and whether one process alone admitted more in that time than the budget it read.

| The pair | Kills traced | Admitted in 50 ms, MiB | Room read, MiB | Both together over the room | One process over its budget |
|---|---|---|---|---|---|
| reserving, with `Reclaim`, 5.4 | 10 | 55 to 195, median 147 | 88 to 162 | 7 | 0 |
| reserving, with `Reclaim`, 6.8 | 11 | 17 to 176, median 136 | 69 to 141 | 7 | 2 |
| reserving, 5.4 | 5 | 106 to 169 | 115 to 156 | 4 | 0 |
| reserving, 6.8 | 1 | 168 | 142 | 1 | 0 |
| asking alone, with `Reclaim`, 5.4 | 19 | 69 to 199, median 107 | 70 to 172 | 13 | 17 |
| asking alone, with `Reclaim`, 6.8 | 20 | 54 to 203, median 125 | 71 to 121 | 19 | 20 |
| asking alone, 5.4 | 5 | 78 to 196 | 74 to 172 | 5 | 4 |
| asking alone, 6.8 | 4 | 41 to 98 | 68 to 79 | 2 | 4 |

- A process that reserves stays within its own budget.
  The 2 on 6.8 are by a count that sums admissions over 50 ms,
  in which a reservation can be released and its room admitted again; they were not looked at one by one.
- Two processes that reserve each admit up to their own budget against the same room.
  In one kill on 6.8 the two admitted 74 and 75 MiB within 12 ms,
  each under a budget of 79 MiB, against a room of 131 MiB.
- A process that only asks is over its own budget by itself, as in the cell of one process.
- The kernel's report of a kill gives `memory: usage 262144kB, limit 262144kB`,
  and the process it killed held 139 to 261 MiB of anonymous memory.
- In the kills where the two together were not over the room, 7 of 21 for the reserving pair with `Reclaim`,
  the window of 50 ms does not show the cause.

### Fewer goroutines and smaller requests

What the other process can have in flight, as a share of the margin, at the largest request; the prediction; the kills.

| Goroutines × largest request | | Share of the margin | Predicted | Kills | Kills, with `Reclaim` | Refused in a run |
|---|---|---|---|---|---|---|
| 4 × 32 MiB | reserving | 2.5 | killed | 3; 2 | 5; 10 | every run |
| 4 × 32 MiB | asking alone | 4.4 | killed | 6; 4 | 20; 20 | every run |
| 2 × 32 MiB | reserving | 1.25 | killed | 0; 0 | 0; 0 | every run |
| 2 × 32 MiB | asking alone | 1.9 | killed | 5; 1 | 3; 6 | every run |
| 1 × 32 MiB | either | 0.63 | not killed | 0; 0 | 0; 0 | never |
| 4 × 8 MiB | reserving | 0.63 | not killed | 0; 0 | 0; 0 | never |
| 4 × 8 MiB | asking alone | 1.1 | killed | 0; 0 | 0; 0 | never |
| 4 × 2 MiB | either | 0.16 and 0.27 | not killed | 0; 0 | 0; 0 | never |

- The cells of 1 goroutine and of 8 MiB and 2 MiB were never refused:
  the pair has at most 64 MiB in flight in 256 MiB, and the least room at an admission was 84 MiB and more.
  No kill there says nothing of the rule.
- Two predictions failed.
  The reserving pair of 2 goroutines was refused in every run, 37 to 318 times in a process without `Reclaim`,
  with the room down to 68 MiB at an admission, and was killed in none of 80 runs.
  A request is between half the largest and all of it,
  so that pair is at 1.25 of the margin at the worst and at 0.94 on average.
  The pair of 4 goroutines of 8 MiB that asks alone was predicted killed and was never refused.

### Beside a process that holds 96 MiB

With a third process that keeps 96 MiB live the pair of 8 MiB is refused.

| Goroutines × largest request | | Share of the margin: worst, average | Kills | Kills, with `Reclaim` | Refusals of a process in a run | Least room at an admission, MiB |
|---|---|---|---|---|---|---|
| 4 × 8 MiB | reserving | 0.63, 0.47 | 0; 0 | 0; 0 | 22 to 536; with `Reclaim` 10 to 69 | 55 to 61 |
| 4 × 8 MiB | asking alone | 1.1, 0.82 | 0; 0 | 0; 0 | 1 to 415; with `Reclaim` 2 to 25 | 55 to 59 |
| 2 × 32 MiB | reserving | 1.25, 0.94 | 0; 1 | 0; 0 | 743 to 961; with `Reclaim` 240 to 448 | 67 to 71 with `Reclaim` |
| 2 × 32 MiB | asking alone | 1.9, 1.4 | 0; 0 | 18; 9 | 873 to 962; with `Reclaim` 159 to 330 | 68 to 78 with `Reclaim` |
| 4 × 32 MiB | either | 2.5 and 4.4 | 20; 20 | 20; 20 | | |

- The reserving pair of 8 MiB was refused in both processes in every run,
  admitted with the room at 55 MiB, which is the margin and the smallest request, and was not killed in 80 runs.
  That is the prediction of the plan, and the test counts by what the plan asked of it.
- The control of 4 goroutines of 32 MiB was killed in every run, but at the start:
  on 6.8 within 25 ms, the pair having read a room of 249 to 253 MiB before the third process had written its memory.
  It shows that a process cannot see what another is about to write; it does not show the steady state.
- The cell that is killed in the steady state beside the same process is the pair of 2 goroutines that asks alone and calls `Reclaim`:
  9 of 20 on 6.8, after 0.6 to 4.8 s, and 18 of 20 on 5.4.
  On 5.4 the kernel killed the third process in 15 of the 18, so the life is not read there.
- Without `Reclaim` the pairs of 2 goroutines of 32 MiB admitted 4 to 32 requests in 5 s and then none:
  the pause described below, which 5 s do not outlast.
  Those 80 runs say as little as the cells that were never refused.
  The one kill among them, of the reserving pair, came 0.5 s into the run.

### For 180 s

The pair of 4 goroutines of 32 MiB ran in `pairlong` and again in `pairpause`, 10 runs a cell on each kernel;
the other cells 5 runs.

| Cell | Kills, 5.4; 6.8 | Life of a killed run, s |
|---|---|---|
| 4 × 32 MiB, asking alone | 10; 10 of 10 | 0.1 to 140.7; 0.1 to 70.9 |
| 4 × 32 MiB, reserving | 10; 9 of 10 | 0.3 to 88.0; 1.8 to 172.9 |
| 2 × 32 MiB, reserving | 0; 0 of 5 | |
| 4 × 8 MiB beside 96 MiB, reserving | 0; 0 of 5 | |
| 4 × 8 MiB beside 96 MiB, reserving, with `Reclaim` | 0; 0 of 5 | |

- The pair of 4 goroutines of 32 MiB without `Reclaim` was killed in 39 of 40 runs, asking alone or reserving.
  A run of 5 s, in which 1 to 8 of 20 were killed, understates it.
- 10 of the 39 kills had no pause before them: 9 came within 3.3 s of the start and one after 10.5 s.
- The other 29 came after a pause, a time of over 5 s in which neither process admits anything.
  After its first requests each process holds buffers that it dropped and has not collected,
  the room stays under the margin and a request, every request is refused, and nothing allocates.
  When a pause before a kill ended, the two processes admitted 3 to 14 requests, 79 to 323 MiB, within 200 ms.
  22 of the 29 kills came within 2 s of the end of a pause, 6 others 2.3 to 8.7 s after one, and one 128 s after.
  A killed run had up to 8 pauses; the reserving run that lived had 9.
- The three cells that were not killed were refused in both processes in every run and did not pause:
  the longest time without an admission was 0.3 s.
  A process of the pair of 8 MiB admitted 5 000 to 6 600 requests and was refused 4 700 to 20 400 times;
  with `Reclaim`, 6 900 to 7 000 and 980 to 2 100.
  A process of the pair of 2 goroutines of 32 MiB admitted 2 400 to 3 300 and was refused 2 000 to 10 800 times.
- In those cells the guard of a process called to return memory 760 to 856 times in the 180 s, 4 to 5 times a second,
  and 1 115 to 1 343 times with `Reclaim`; every call gave room back.
  The collector took 0.6 to 1.5 s of processor time in a process over the run.
  That is the case of open question 19 of the design, calls that help and do not grow rarer.

### What ends a pause

The runs of `pairpause` had 37 pauses, 6.2 to 33.0 s long.
The first pause of a run, which starts with the run, was 12.3 to 12.8 s long on 5.4 and 17.8 to 20.5 s on 6.8.

- In a pause no guard called to return memory and the runtime made no forced collection, in either process;
  the one exception is a call on 5.4 that gave nothing back.
  On 5.4 one process made 2 to 3 collections that were not forced in 4 of the pauses.
  A process was refused 1 500 to 11 900 times in one.
- Around the end of 34 of the 37 pauses, in the second before it and the second after,
  the guard of at least one process had called, 1 to 5 times,
  and every call gave room back.
  The other 3 were followed by a kill within 0.5 s, before the next line of either process.
  The lines come once a second, so they do not say whether a call came before the first admission.
- The admissions do.
  In 34 of the 37 the process admitted first held at most 6 MiB of runtime memory at that admission,
  every buffer returned;
  in the other 3 it held 100 to 111 MiB, and the room had come from the other process.
- So a pause ends when a guard's own call returns the buffers of its process.
  The guard calls when its estimate of the garbage is at least a hundredth of the total, 2.6 MiB here,
  and more than the available amount, which in a pause is under the smallest request.
  The buffers of a pause were live at the last collection and dropped after it, so the estimate does not hold them:
  it grows only by what the process allocates while it is refused.
  What that is was not isolated.
  What a sample allocates, open question 18 of the design, would reach 2.6 MiB in a time of this order,
  and the pauses of over 30 s are also as long as the net waits; neither was measured here.

## Conclusion

- The reserving pair is killed across processes.
  Each guard keeps its own process within its budget, the room less the margin,
  and both read the same room: together they admit up to twice the budget.
  One process that reserves was not killed with the same 8 goroutines.
- A process that only asks is over its budget by itself; that was known, and the traces show it in nearly every kill.
- The rule of the design held where it was tested.
  With no more than 0.63 of the margin in flight in the other process, the reserving pair was refused in every run
  and not killed: in 80 runs of 5 s and in 20 of 180 s, an hour of running at the margin.
  At 1.25 of the margin at the worst, 0.94 on average,
  it was killed in none of the 120 runs of 5 s in which it went on admitting, and in none of 10 of 180 s;
  the 40 runs beside the third process without `Reclaim` paused, and one of them was killed 0.5 s in.
  At 2.5 it was killed in 19 of 20 runs of 180 s.
- The plan's prediction that a pair above the margin is killed was wrong for the reserving pair at 1.25:
  the rule says when the margin covers, not when a kill follows.
- With `Reclaim` after a refusal a pair that asks alone above the margin is killed within seconds:
  beside the third process, 2 goroutines of 32 MiB in 27 of 40 runs of 5 s.
  Without it the same pair admitted 4 to 16 requests, paused, and was not killed in its 5 s,
  which is too short to see a pause end.
  Each call opens the room to every goroutine of every process at once.
- Without `Reclaim` a pair far above the margin pauses, for 6 to 33 s at a time, and is killed when the room opens:
  a guard's own call ends the pause, and every goroutine of both processes is admitted against the room it made.
  The rate of kills over 5 s says little about it: it counts the kills of the start.
- The change of plan 011 does not matter to any of this.

What a guard can still do, by itself, for processes that ask for more than the margin covers is nothing that was found here:
the cells that lived are the ones in which the program kept what each process has in flight under the margin.

## Limits

- Two processes, one size of cgroup, one hold time and one interval.
  With more processes the rule sums over the others; that sum was not varied here.
- The cells under the margin that were refused have requests of 8 MiB at most, 3% of the limit.
- The pair of 4 goroutines of 8 MiB that asks alone, at 1.1 of the margin at the worst, was not run for 180 s.
- The pairs of 2 goroutines of 32 MiB beside the third process paused without `Reclaim` and were not run for 180 s,
  so what follows their pause was not seen.
- Every cell holds a buffer for 100 ms, one interval of the guard,
  so what a process has in flight and what it admits within an interval are the same amount here;
  the rule is about the second, and a longer hold was not run.
- The window of 50 ms before the last admission does not explain 7 of the 21 kills of the reserving pair with `Reclaim`.
- The control beside the third process was killed at the start, before that process had written its memory;
  the cells were not run with the pair starting later.
- On 5.4 the kernel may kill the process that holds the most,
  so the life of a killed run is read on 6.8 alone in the cells with a third process.
- What makes a guard call at the end of a pause was not isolated.
- Staggering what is admitted when the room opens after a pause was not tried.
