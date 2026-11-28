# 008 — The sampler under a small CPU quota

- Status: done

## Goal

Find out what the guard's sampling costs a Kubernetes pod with a small CPU limit and several guarded processes,
and whether a guard stays fresh there.
A guard at 100 ms took 0.32% of one core on 6.8 and 0.39% on 5.4, and at 250 ms 0.15% and 0.17%,
measured on a guest with 2 processors and no CPU limit
([report](../research/2026-11-27-guard-on-target-kernels.md)).
A pod limited to 300 millicores with ten guarded processes would spend about a tenth of its quota on sampling, if the cost holds there.

## Scope

In scope:

- One systemd scope held to 30% of a processor on each target kernel, the CFS quota Kubernetes sets for a CPU limit of 300m,
  holding 1, 6 and 10 probe processes, each with its own guard at intervals of 100 ms and 500 ms;
  idle, and beside a loop that keeps the quota busy; and the same processes without guards.
- The scope's `cpu.stat`: the processor time used, the periods throttled and the time throttled, over 2 minutes.
- Each guard's freshness: the widest gap between two successful samples, and whether it went stale.
- One call to `debug.FreeOSMemory` under the same quota, over a live heap of bytes and over one rich in pointers:
  how long it takes and how much of the pod it throttles.

Out of scope:

- A sampler shared by the processes of a pod; that needs coordination across processes, which the owner has ruled out for now.
- Reading `memory.stat` less often; a later plan, if this one shows the cost matters.

Depends on [003-sampler-and-guard.md](003-sampler-and-guard.md).

## Steps

- [x] A part that runs N guarded probes in one scope with a CPU quota, and reads the scope's `cpu.stat` at the end.
- [x] Idle and with the quota kept busy, 1, 6 and 10 processes, at 100 ms and 500 ms, and the baseline without guards, on 5.4 and 6.8.
- [x] The call to return memory under the quota, over both heaps.
- [x] The report, and a sentence in the README on the interval for many processes under a small CPU limit.

## Verification

- The report gives, for each count of processes and interval, the share of the pod's quota the guards take,
  as the difference from the baseline, and the throttled time.
- The report says whether any guard went stale, and the widest gap between two successful samples.
- The report gives how long one call to return memory took under the quota, for both heaps.

## Outcome

Done 2026-11-29 ([report](../research/2026-11-29-sampler-under-cpu-quota.md)).
Under 300 millicores, 10 guarded processes take 6.8% of the quota on 6.8 and 8.6% on 5.4 at 100 ms,
and 1.5% and 1.9% at 500 ms; one process takes about 1% at 100 ms.
With the quota used up no guard went stale, and a sample came at most half an interval late.
One call to return memory over a live heap of 128 MiB rich in pointers took 100 to 200 ms of wall time
and about 55 ms of processor time, and once paused the program 101 ms on 6.8.
The README recommends 500 ms for many processes under a small CPU limit.
