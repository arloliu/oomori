# 015 — A level that skips low

- Status: todo

## Goal

Measure whether the level of a process goes from normal to critical with no sample at low in between,
when a burst or the other processes fill the cgroup at once.
This is open question 15 of the [design](../design.md#open-questions):
the free heap counts as room only where the Go runtime layer binds first,
so when the usage of other processes makes the cgroup bind, the whole of it leaves the budget in one sample.
Under the steady growth of [plan 009](009-pressure-level-and-reclaim.md) the level never skipped low.

## Scope

In scope:

- A process that holds a free heap counted as room, beside processes that fill the cgroup at once.
- A burst in one process.
- The normal case and the stress test of the design envelope.

Out of scope:

- A remedy; if a run skips low, a plan of its own measures one.

Comes after [014-calls-that-help-under-stress.md](014-calls-that-help-under-stress.md) by the owner's choice.

## Steps

- [ ] Predictions, written before the runs.
- [ ] The cells, on both target kernels.
- [ ] The report, and the design brought up to date.

## Verification

Read by the owner's rule of 2026-12-03, in the [specification](../spec.md):

- A run skips low when a process reads critical and read no sample at low before it.
- No run of any cell skips low: open question 15 is settled.
  Any run that does: a plan of its own measures a remedy.
- The time from the first sample at low to the first at critical is reported for every cell.

## Outcome
