# 013 — Large requests made at once by several processes

- Status: done

## Goal

Find out what a guard can still do where processes in one cgroup, of a number that is not fixed,
each make large requests at once, and say so in the documentation.
[Plan 010](010-memory-limit-that-follows-the-container.md) measured the first consumer's burst
([report](../research/2026-12-02-memory-limit-that-follows-the-container.md)):
the fixed limit, a limit that follows the room, a margin of 40% and a call to `Reclaim` after a refusal did not keep it alive,
and reserving lowered the kills without ending them.
This plan measures; processes still do not coordinate, by the owner's decision of 2026-11-29.

## Scope

In scope:

- Why two processes that reserve and call `Reclaim` after a refusal are still killed in 8 to 10 of 20 runs:
  what each had admitted and reserved, and what the cgroup held, at the kill.
- The burst over a time long enough for the net, 60 s and more:
  without `Reclaim` a run of 5 s admits nearly nothing after its first requests, so it does not show what follows.
- The kill rate against the size of a request and the number of callers,
  down to requests in flight that the margin covers by the rule of the design.
- What the documentation should tell a program to bound in each process.

Out of scope:

- Coordination across processes.
- A `GOMEMLIMIT` that moves.

Depends on [010-memory-limit-that-follows-the-container.md](010-memory-limit-that-follows-the-container.md).

## Steps

- [x] The pair that asks alone and calls `Reclaim`, 20 runs, on the library before plan 011:
      whether the change to what holds `Reclaim` back matters to these kills.
- [x] The probe prints, at each admission, what a process has reserved and reads of the cgroup.
- [x] The pair that reserves and calls `Reclaim`, 20 runs, with those lines.
- [x] The burst for 180 s, asking alone and reserving, without `Reclaim`;
      with `Reclaim` the pair is killed inside 5 s, so that arm was not run longer.
- [x] The burst with requests of a quarter and a sixteenth of the size, and with 1 and 2 callers in a process.
- [x] The same beside a third process that holds memory, added when the smaller requests were never refused.
- [x] The report; the design and the README.

## Predictions

Written before the cells of the fourth step ran.
The margin is 20% of 256 MiB, 51 MiB.
By the rule of the design a guard is covered
while what the other processes can admit before its next sample stays under the margin.
For a process that reserves that is what the other process has in flight;
for one that only asks it is what every other caller has, its own process's included.

| Callers in a process | Largest request | Reserving: in flight elsewhere, of the margin | Asking alone: of the margin |
|---|---|---|---|
| 4 | 32 MiB | 128 MiB, 2.5 | 224 MiB, 4.4 |
| 2 | 32 MiB | 64 MiB, 1.25 | 96 MiB, 1.9 |
| 1 | 32 MiB | 32 MiB, 0.63 | 32 MiB, 0.63 |
| 4 | 8 MiB | 32 MiB, 0.63 | 56 MiB, 1.1 |
| 4 | 2 MiB | 8 MiB, 0.16 | 14 MiB, 0.27 |

Predicted: no kill in 20 runs where the figure is under 1, and kills where it is above.
A kill in a cell under 1 means the rule of the design, and the advice given to the first consumer from it, is wrong.

### Second round

Written after the cells above ran and before the cells `pairheld` and `pairheldlong`.
The cells of 1 caller of 32 MiB and of 4 callers of 8 MiB and of 2 MiB were never refused:
the pair had at most 64 MiB in flight in a cgroup of 256 MiB, so no kill there says nothing of the rule.
The reserving pair of 2 callers of 32 MiB was refused in every run and killed in none of 40,
against the prediction; a request is between half its largest size and all of it,
so that pair is at 1.25 of the margin at the worst and at 0.94 on average.

A third process now keeps 96 MiB live, so that the pair of 4 callers of 8 MiB is refused.

| Cell beside the third process | In flight elsewhere, of the margin: at the worst, on average | Predicted |
|---|---|---|
| 4 callers of 8 MiB, reserving | 0.63, 0.47 | no kill in 20 runs of 5 s and none in 5 runs of 180 s |
| 4 callers of 8 MiB, asking alone | 1.1, 0.82 | not predicted |
| 2 callers of 32 MiB, either | 1.25 and 1.9, 0.94 and 1.4 | not predicted |
| 4 callers of 32 MiB, either | 2.5 and 4.4, 1.9 and 3.3 | killed; the control |

The first row counts as a test only where both processes of the pair were refused in a run
and the least room at an admission was under 70 MiB.
If the control is not killed the cells test nothing.
The reserving pair of 2 callers of 32 MiB without the third process also runs for 180 s, 5 times, not predicted.

## Verification

Each is a measurement the report gives, on both target kernels.

- For each kill of the reserving pair, the sum of what the processes had admitted and the room they had read.
- The kill rate and the admissions of the burst over 60 s.
- The largest requests in flight, as a share of the margin, at which no run of 20 was killed.

## Outcome

[Report](../research/2026-12-03-large-requests-from-several-processes.md).

- The reserving pair is killed across processes:
  each guard keeps its own process within its budget, and both read the same room.
  One process that reserves, with the same 8 goroutines, was not killed.
- The rule of the design held where it was tested:
  with at most 0.63 of the margin in flight in the other process the reserving pair was refused and not killed,
  in 80 runs of 5 s and 20 of 180 s.
  Of the first round's predictions, the three cells under the margin were never refused and tested nothing,
  and the reserving pair at 1.25 of the margin, predicted killed, was not.
  The second round's prediction held; its control was killed at the start of every run, not in the steady state.
- The pair at 2.5 of the margin without `Reclaim` was killed in 39 of 40 runs of 180 s,
  mostly when a guard's own call ended a pause in which both processes were refused everything.
- The change of plan 011 does not matter to these kills.
- The design names the bound a program keeps, and open question 20, what is admitted when the room opens;
  the README gives the bound.
