# 019 — One gap between the guard's own calls, with a ceiling

- Status: done

## Goal

Build the cap that [plan 017](017-gap-that-doubles-while-the-room-stays-short.md) measured
and the owner adopted on 2026-12-04 ([specification](../spec.md), requirement 11 and its decision log),
and close open question 19 of the [design](../design.md#open-questions).

The gap between two calls the guard makes on its own to return memory doubles after each such call
while the room stays short, whether or not the call helped, up to a ceiling of 30 s by default.
One option lets a caller with processor time to spare lower the ceiling.
The guard keeps one gap for its own calls where the variant kept two.

## Scope

In scope:

- **The rule**, one gap in place of the variant's two.
  - After a call the guard made on its own, for its estimate of the garbage or for the first waiter in line,
    the gap doubles: from 20 times the call or one interval, up to the ceiling.
  - After a call that did not help, whoever asked for it, the gap doubles as today,
    and after such a call of the net it is the ceiling at once.
    The ceiling is the one cap: today's rule let the gap grow to the stale age where that is longer than 30 s, and this does not.
  - A call of the guard's own that could not be judged, the runtime not read, doubles the gap like any other of its calls;
    today's rule left the gap as it was.
  - A call that helped no longer returns the gap.
    The gap returns once there has been no call and no short sample for as long as the gap is:
    short of the estimated garbage, or with a waiter that has waited two samples.
  - A call that the net or a `Reclaim` asked for, and that helped, leaves the gap as it is.
    Neither is held by more than it is today: the net waits 30 s or more after any collection,
    and `Reclaim` has a gap of its own.
- **The option** `WithMaxFreeGap`: the ceiling, above 0 and at most 30 s, 30 s by default.
  A lower ceiling stops every growth of the gap sooner, also where the calls do not help; its documentation says so.
  The owner confirmed the name on 2026-12-04.
- **The probe and the cells**: the environment variable of the variant goes;
  the probe takes the ceiling as a flag, and the cells of plan 017 run on the default and on a lower ceiling.
- **The documents**: the design, the README and the Godoc describe the rule;
  the README says that a process held at the margin sheds and calls `Reclaim`.

Out of scope:

- A ceiling above 30 s: 60 s cost no less and admitted half as much.
- The 30 s without a call after a call of the net that did not help, and a waiter granted while a call runs:
  seen in plan 017, not measured apart.
- A rule that reads the CPU limit or counts the processes of the container.

## Steps

- [x] The rule and the option, with unit tests: the doubling, the ceiling, what returns the gap,
      a call of the net and of `Reclaim`, and the option's bounds.
- [x] The probe's flag and the cells.
- [x] One confirmation on 6.8, by the owner's choice of 2026-12-04 a small set of runs, about two hours:
      `herdgap` with 3 and with 10 processes, 2 pairs each, with the control that waits, about an hour;
      the cost with heaps that are all live for 600 s, past the net's first calls,
      the cell `costlong` of [plan 011](011-net-calls-and-reclaim-gap.md), once;
      `gapwaiters` once on the default and once on a ceiling of 5 s, and `gapdrop` once.
      `gapbursts` is left to the unit tests.
- [x] The design, the README and the Godoc; open question 19 closed.

## Verification

- The unit tests, with the race detector, and the lint.
- `herdgap`, by the specification's rule for processes held at the margin: how often each process calls.
  A process calls no more often than under the variant on 6.8: 12 to 13 times in 300 s with 3 processes, 10 to 44 with 10.
  No process is killed.
  The cost net of the loop of a refused caller is reported beside the variant's pairs, 1.7% to 2.2% and 2.5% to 4.6%,
  and not judged.
- With heaps that are all live: within the aims of the specification, 2% with 3 processes and 5% with 10, as in plan 011.
- `gapwaiters`: the waits double to the ceiling and none is longer than the ceiling and a call;
  the gap has returned after the quiet time.
  On the ceiling of 5 s the same, to that ceiling.
- `gapdrop`: the request is admitted at the guard's next call, within the ceiling of its last.

## Outcome

- **Built**: the rule and `WithMaxFreeGap` as scoped, with unit tests;
  the probe takes the ceiling from an environment variable and not from a flag, so that its spawned copies inherit it.
- **Confirmed** on 6.8, in about two hours ([report](../research/2026-12-04-one-gap-with-a-ceiling.md)).
  - `herdgap`: no process was killed.
    A process called 11 to 14 times in 300 s with 3 processes and 10 to 20 with 10.
    The bound of 12 to 13 with 3 processes is missed by one call in one process of six, whose gap began lower;
    from 110 s on every process called once in 30 to 31 s, which is what the ceiling bounds.
    Net of the loop the guards cost 2.0% with 3 processes and 3.0% and 3.9% with 10, within the variant's pairs.
    One of the two pairs with 3 processes does not count: its control had 400 ms of steal time in one window.
  - Heaps that are all live: 0.8% against the aim of 2% and 1.9% against 5%,
    and the costliest 10 s not above that without a guard.
  - `gapwaiters`: the waits doubled to 30.1 s and to 5.1 s, none longer, and the gap had returned after the quiet time.
  - `gapdrop`: admitted at the guard's next call, 28.2 s and 29.5 s after the drop.
- **Differs from the plan**: the bound on the calls with 3 processes, as above.
  5.4 was not run on this revision.
- Open question 19 of the design is settled.
