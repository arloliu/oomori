# 009 — A pressure level and a call to reclaim

- Status: todo

## Goal

Build what requirements 12 and 13 of the [specification](../spec.md) ask for:
a pressure level a process reads as cheaply as a query,
and a call that collects once the process has shed and reports the room that came back.
Measure the acceptance criteria that rest on them, and choose the defaults by the results.

## Scope

In scope:

- The level: normal, low and critical, loaded from an atomic value.
  Critical when the budget is at or under 0.
  Low when the budget is under a threshold, 10% of the total to start with.
  A level is left only past a hysteresis, 2% of the total to start with.
  A sample may take the level from normal to critical directly.
  A failed sample keeps the level, and the state says degraded; a stale guard is stale, not critical.
- The thresholds as options.
- Which process sheds first, with several in one cgroup:
  the fixed threshold,
  against a rule that puts a process at low once its own usage exceeds a multiple of the budget that is left.
- The call to reclaim.
  It runs on the goroutine that makes the guard's own calls to return memory, never on the caller's.
  Callers at the same time share one operation, which ends when the sample taken after the call is published.
  It returns the available amount, whether it collected, and when to ask again.
  Inside the least gap between two calls it does not collect, and the guard makes the call up once when the gap ends.
  The longer gap after calls that did not help does not hold it back.
  It returns `ErrStale` on a stale guard, `ErrClosed` on a closed one,
  and the context's error when the context ends first.
  `WithoutFreeOSMemory` stops only the guard's own calls; a call to reclaim still collects.
  An object dropped after the collection began can survive it (read);
  the documentation tells the caller to drop first and call after.
- A drop of small objects: objects of about 64 bytes linked by pointers, dropped a batch at a time,
  the shape of the first consumer's largest queue.
- The configuration of the first consumer:
  queries without reservations, and `GOMEMLIMIT` at 90% of the limit in each of 2 processes.
- Two things weighed, not built unless the results call for them:
  `memory.high` read as a ceiling for the level low, and a level computed without the free heap counted as room.

Out of scope:

- A callback or a channel for the level, and any coordination across processes.
- The form of a reservation that waits.
- Setting `GOMEMLIMIT`;
  see [010-memory-limit-that-follows-the-container.md](010-memory-limit-that-follows-the-container.md).

Depends on [007-shorter-gap-between-calls.md](007-shorter-gap-between-calls.md),
which settles the rule for the guard's own calls.

## Steps

- [ ] The level and its options, with unit tests of the thresholds, the hysteresis and the states.
- [ ] The call to reclaim, with unit tests of the shared operation, the gap, the call made up and the states.
- [ ] Probe parts: a slowly rising load that reads the level;
      a drop followed by the call, over heaps of bytes, of pointers and of small objects;
      processes in one cgroup that shed by their level, under both rules for who sheds first.
- [ ] The runs on 5.4 and 6.8, 20 where a kill rate is judged, and the stress test of the design envelope.
- [ ] The report; the owner's choice of the rule and the thresholds; the specification, the design, the README and Godoc.

## Verification

Each is a measurement the report gives, on both target kernels.

- The time from the level low to the first refused request, at stated request sizes and rates of growth, under both rules.
- After a drop and a call that collected: whether the sample after it reports the room,
  and how long the call held its caller, for each of the three heaps.
- With several processes, which of them shed and how much, under both rules.
- In the stress test, the processor time the guards take over any 10 s as a share of the CPU limit,
  with the time throttled and the collector's pauses.
- The kill rate of the existing runs and of the first consumer's configuration, against `main`, 20 runs each.

## Outcome

Filled in when the plan is done.
