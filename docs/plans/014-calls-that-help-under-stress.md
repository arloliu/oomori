# 014 — Calls that help, and the bound in flight, with three and ten processes

- Status: todo

## Goal

Measure what the guards' calls to return memory cost when every call helps,
in the stress test of the design envelope,
and whether the bound on what a process has in flight holds with more than two processes.
The first is open question 19 of the [design](../design.md#open-questions):
the gap between two calls grows only while they do not help,
and two processes refused at the margin called 4 to 5 times a second each
([plan 013](013-large-requests-from-several-processes.md)).
The second was measured with two processes only.

## Scope

In scope:

- Processes that reserve and are refused at the margin, as in plan 013:
  3 in the normal case of the design envelope and 10 in the stress test.
- For each number, what is in flight within the bound, the margin divided by the other processes, and above it.

Out of scope:

- A cap on calls that help; if the aims are not met, a plan of its own measures one.
- Coordination among processes.

Depends on [012-what-a-sample-allocates.md](012-what-a-sample-allocates.md)
and [013-large-requests-from-several-processes.md](013-large-requests-from-several-processes.md).

## Steps

- [ ] The memory limit of the stress test, the sizes of the requests and the control for the cost,
      chosen and written down:
      the guard shapes this load, so the same processes without one do not do the same work.
- [ ] Predictions, written before the runs.
- [ ] The cells with 3 and with 10 processes, for 180 s, on both target kernels, with the host's load logged beside them.
- [ ] The report, and the design brought up to date.

## Verification

Read by the owner's rule of 2026-12-03, in the [specification](../spec.md):

- The guards' processor time as a share of the CPU limit is at most 5% over the run in the stress test
  and 2% in the normal case, and the costliest 10 s no more than the aim above the costliest 10 s of the control:
  open question 19 is settled as accepted.
  Above either aim, a plan of its own measures a cap.
- The kills within the bound and above it are reported for each number of processes.
  A cell counts only where its processes were refused.

## Outcome
