# 008 — The sampler under a small CPU quota

- Status: todo

## Goal

Find out what the guard's sampling costs a Kubernetes pod with a small CPU limit and several guarded processes,
and whether a guard stays fresh there.
A guard at 100 ms took 0.32% of one core on 6.8 and 0.39% on 5.4, and at 250 ms 0.15% and 0.17%,
measured on a guest with 2 processors and no CPU limit
([report](../research/2026-11-27-guard-on-target-kernels.md)).
A pod limited to 300 millicores with ten guarded processes would spend about a tenth of its quota on sampling, if the cost holds there.

## Scope

In scope:

- One pod with a CPU limit of 300m on each target kernel, holding 1, 6 and 10 probe processes,
  each with its own guard at intervals of 100 ms and 500 ms, idle and under a steady load; and the same pod without guards.
- The pod's `cpu.stat`: the processor time used, the periods throttled and the time throttled, over 5 minutes.
- Each guard's freshness: the widest gap between two successful samples, and whether it went stale.
- One call to `debug.FreeOSMemory` under the same quota, over a live heap of bytes and over one rich in pointers:
  how long it takes and how much of the pod it throttles.

Out of scope:

- A sampler shared by the processes of a pod; that needs coordination across processes, which the owner has ruled out for now.
- Reading `memory.stat` less often; a later plan, if this one shows the cost matters.

Depends on [003-sampler-and-guard.md](003-sampler-and-guard.md).

## Steps

- [ ] A part that runs N guarded probes in one pod with a CPU limit, and reads the pod's `cpu.stat` before and after.
- [ ] Idle and steady, 1, 6 and 10 processes, at 100 ms and 500 ms, and the baseline without guards, on 5.4 and 6.8.
- [ ] The call to return memory under the quota, over both heaps.
- [ ] The report, and a sentence in the README on the interval for many processes under a small CPU limit.

## Verification

- The report gives, for each count of processes and interval, the share of the pod's quota the guards take,
  as the difference from the baseline, and the throttled time.
- The report says whether any guard went stale, and the widest gap between two successful samples.
- The report gives how long one call to return memory took under the quota, for both heaps.

## Outcome

Filled in when the plan is done.
