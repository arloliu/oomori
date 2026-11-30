# The calls to return memory: when to call, and how far apart

- Date: 2026-11-29 to 2026-11-30
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1 in the hybrid layout;
  6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2;
  both under QEMU with KVM, 4 GiB, 2 processors
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the builds in the table under Method, each an `exp/` tag

## Question

Under the rule of plan 006 the guard calls `debug.FreeOSMemory`
whenever a sample finds less room than the Go heap could give back,
no sooner than the stale age after the last call.
That rule costs the paced steady load three quarters of its throughput
([report](2026-11-29-guard-with-bound-spare.md)).
Does a shorter gap give the throughput back, and what do the calls then cost a process held to 300 millicores
whose heap is all live, so that no call can help?
Which rule for when to call, how to judge a call and how to space the calls keeps both costs low,
and how long after a cache is dropped does each rule admit a request that needs the room?
Plan 007 asks it.

## Method

`kerneltest/guest/vm.sh oom` on each guest; each run is the probe in a new transient systemd scope with a memory limit.
The interval is 100 ms and the stale age 1 s in every run.

### The builds

| Build | Tag | Commit | When it calls, and the gap |
|---|---|---|---|
| 006 | `exp/2026-11-29-free-rule006-counted`, `-counted-1g` | `ce3e661`, `f741c0a` | The rule of plan 006, in `main`: room short of every heap object and the free heap; gap of the stale age, doubled while the room does not rise. The calls are counted. |
| 006, 10 runs | parent of `exp/2026-11-28-free-gap-interval` | `6964407` | The same rule, before the calls were counted. |
| A | `exp/2026-11-28-free-gap-interval`, `exp/2026-11-29-free-gap-interval` | `7695c60`, `3bc1c22` | 006 with a gap of one interval. |
| B | `exp/2026-11-29-free-estimate` | `5c1416f` | Room short of the estimated garbage, the heap objects beyond the live heap of the last collection and the free heap. Short of every heap object only as a net, once no collection completed for 30 s and a jitter of up to 3 s. A call judged by what the runtime released. Gap of one interval. |
| B5 | `exp/2026-11-29-free-net5`, `-net5-counted` | `1a198a9`, `93fac9b` | B with a net of 5 s. |
| C | `exp/2026-11-29-free-floor` | `e29e681` | B, and the gap at least 10 times the wall time of the last call. |
| D | `exp/2026-11-29-free-estimate-spaced` | `f31a651` | B, judged by what the runtime holds, its total less what it released; the gap at least 20 times the last call; the gap doubles after a call that did not help, up to 2 minutes, and from 30 s after one the net asked for. |
| E | `exp/2026-11-29-free-cap30` | `18ae546` | D with the doubling stopped at 30 s. The rule kept. |
| E, the sweep under `-gate` | `exp/2026-11-29-free-cap30-gated-sweep` | `639154c` | The guard of E; the guest script labels the sweep's enforced cells so that `-gate` stops them at a first kill. |

In every build a waiter of `Reserve` that has waited two samples also asks for a call, under the same gap.
The two commits of a row differ in the probe and the guest script, not in the guard,
except that the second of 006 and of B5 adds the counters `FreeCalls` and `FreeCallsHelped` to the statistics.
Where a build has no counters the calls are the forced collections the runtime counts;
in every build with counters the two numbers were equal.

### The cells

- `alllive`: one worker over a live heap rich in pointers that leaves no room for any request,
  in a scope with `CPUQuota=30%`, the CFS quota of a 300m limit, for 3 minutes, with a margin of 5%.
  192 MiB live in 256 MiB with requests of 128 MiB, GOGC 100 and off;
  and 768 MiB live in 1 GiB with requests of 512 MiB.
  Every request is rejected.
  The scope's `cpu.stat` gives the processor time used, the periods and the time throttled.
  The share of the quota is the usage over 30 ms for each period the scope ran, about 54 s over the 3 minutes;
  it includes the probe's own work.
  A run the kernel killed while the probe built its heap, before the first request, is left out;
  the counts of valid runs are given.
- `drop`: 160 MiB of buffers live at the last collection are dropped in a scope of 256 MiB,
  then the probe asks for 128 MiB until it is admitted, by `TryReserve` every 100 ms or by one `Reserve`;
  GOGC 100 and off, a margin of 5%.
  And in 1 GiB a cache of 640 MiB is held for 100 s first, past the calls that find it live,
  then dropped, and the probe asks for 512 MiB.
- `gap`: the steady load of plan 004, 128 MiB live in 256 MiB with `GOMEMLIMIT` at 90%, 2 workers, buffers of 1 MiB,
  a margin of 20%, 5 s a run; the live heap of byte slices or rich in pointers; paced at 200 MiB/s or flat out.
- `steady`: the same load with a live heap of byte slices, at margins of 20% and 50%, enforced and in shadow.
- `burst`, `retain`, `frag`, `fragcredit`: the kill parts of plan 006
  ([report](2026-11-28-spare-memory-under-retained-growth.md)).
  With `-gate`, each enforced cell stops at its first kill.
- `sweep`: `GOMEMLIMIT` at 75%, 80% and 85% against margins of 10%, 15% and 20%:
  a burst that fits, for the false rejections, and one that does not, for the kills
  ([report](2026-11-28-sweep-steady-and-spare-memory.md)).

The guard's runs of plan 003 that the calls bear on were run again under E, by `vm.sh guard`; the result names them.

B, B5 and C ran on 6.8 only, as a screen, and so did `alllive` and `drop` under A;
006, D, E and the other cells under A ran on both kernels.

## Result

### The calls over a heap that is all live

192 MiB live in 256 MiB under 300 millicores, 3 minutes.
The ranges cover the valid runs of both GOGC settings.

| Build | Kernel | Valid runs | Calls | Judged to help | Share of the quota | Throttled |
|---|---|---|---|---|---|---|
| 006 | 6.8 | 5 | 111–119 | 75–91 | 22.4–23.8% | 17–24 s |
| 006 | 5.4 | 8 | 135–140 | 129–138 | 26.9–27.5% | 30–37 s |
| A | 6.8 | 3 | 438–460 | not counted | 66.7–69.1% | 43–67 s |
| B | 6.8 | 2 | 6 | not counted | 4.3% | 1.6 s |
| B5 | 6.8 | 5 | 22–23 | 2 | 7.2–7.5% | 3.6–5.9 s |
| C | 6.8 | 4 | 6 | not counted | 4.4–4.7% | 1.4–1.8 s |
| D | 6.8 | 4 | 6 | 5 | 4.3–4.5% | 1.5–1.9 s |
| D | 5.4 | 3 | 6 | 5 | 4.9–5.1% | 1.3–1.8 s |
| E | 6.8 | 5 | 5–6 | 5 | 4.3–4.4% | 1.1–1.7 s |
| E | 5.4 | 3 | 6 | 5–6 | 5.0–5.1% | 1.7–1.8 s |

768 MiB live in 1 GiB, GOGC 100.

| Build | Kernel | Valid runs | Calls | Judged to help | Share of the quota | Throttled |
|---|---|---|---|---|---|---|
| 006 | 6.8 | 2 | 73–75 | 48–54 | 47.4–50.8% | 65–78 s |
| 006 | 5.4 | 2 | 85–86 | 80–82 | 54.1–56.0% | 76–83 s |
| E | 6.8 | 4 | 6 | 0 | 7.5–11.5% | 7.0–15.3 s |
| E | 5.4 | 4 | 5–6 | 0–1 | 8.4–8.8% | 7.3–10.3 s |

Under 006 the gap does not grow:
the room rose after most calls though the heap was all live, so most were judged to help.
Under B to E the estimate never asks, since nothing was made since the last collection, and the net asks every 30 s.
In 256 MiB five of the six calls returned a hundredth of the total,
the garbage of the probe and of the sampler over 30 s;
in 1 GiB one call of 47 did, and the gap stayed at 30 s because the doubling stops there.
Three of the four runs of E on 6.8 used 7.5% to 8.0%; the scope of the fourth ran 7 s longer and used 11.5%.
Build D was not run over the heap of 1 GiB.

### From a dropped cache to the first admission

160 MiB dropped in 256 MiB, then a request of 128 MiB.
The ranges cover GOGC 100 and off.

| Build | Kernel | Runs | `TryReserve` | `Reserve` |
|---|---|---|---|---|
| 006 | 6.8 | 4 | 0.80–0.90 s | 0.77–0.88 s |
| 006 | 5.4 | 4 | 0.90–1.81 s | 0.77–1.87 s |
| A | 6.8 | 6 | 0.20–0.30 s | 0.07–0.28 s |
| B | 6.8 | 6 | 31.0–32.9 s | 0.17–0.18 s |
| B5 | 6.8 | 6 | 4.9–5.3 s | 0.17–0.18 s |
| C | 6.8 | 6 | 29.9–32.5 s | 0.17–0.18 s |
| D | 6.8 | 4 | 30.4–31.7 s | 0.17–0.18 s |
| D | 5.4 | 4 | 30.1–32.5 s | 0.17–0.18 s |
| E | 6.8 | 4 | 30.2–31.2 s | 0.17–0.18 s |
| E | 5.4 | 4 | 30.1–31.3 s | 0.16–0.17 s |

A dropped cache was live at the last collection, so it is not in the estimate:
with `TryReserve` only the net finds it, 30 s and the jitter after the last collection.
A waiter asks for a call after two samples.
Under 006 the probe's request had drawn a call just before, and the waiter's call waited out the stale age.

640 MiB held for 100 s in 1 GiB, then dropped, then a request of 512 MiB, GOGC 100, 2 runs each.

| Build | Kernel | Calls while held | `TryReserve` | `Reserve` |
|---|---|---|---|---|
| 006 | 6.8 | 67–72 | 0.2–1.7 s | 0.6–1.4 s |
| 006 | 5.4 | 89–90 | 0.2–1.0 s | 0.3–0.4 s |
| D | 6.8 | 2 | 110–114 s | 114 s |
| D | 5.4 | 2 | 25–27 s | 0.12 s |
| E | 6.8 | 3 | 24.2–25.4 s | 20.2–26.8 s |
| E | 5.4 | 3 | 26.7–29.8 s | 26.2–29.0 s |

Under D on 6.8 the two calls of the net while the cache was held did not help,
so the gap stood at 2 minutes when the cache was dropped,
and the gap holds back every call, the waiter's too.
On 5.4 both calls were judged to help and the gap was one interval.
Under E the gap is 30 s at most, and the waiter's call waits for it like any other.

### The throughput of the steady load

128 MiB live in 256 MiB, a margin of 20%, enforced; MiB/s, the mean of the runs not killed.
Paced, the load asks for 200 MiB/s.

| Build | Kernel | Runs | Bytes, paced | Bytes, flat out | Pointers, paced | Pointers, flat out |
|---|---|---|---|---|---|---|
| 006 | 6.8 | 10 | 49.0 | 80.6 | 30.8 | 38.8, 1 killed |
| 006 | 5.4 | 10 | 49.0 | 78.8 | 30.9 | 48.2 |
| 006 | 6.8 | 5 | 49.1 | 77.0 | 30.8 | 46.4 |
| 006 | 5.4 | 5 | 49.0 | 77.0 | 31.1 | 56.4, 2 killed |
| A | 6.8 | 10 | 200.0 | 263.7 | 170.5 | 202.3 |
| A | 5.4 | 10 | 200.0 | 264.9 | 171.0 | 203.6, 1 killed |
| B | 6.8 | 5 | 200.0 | 263.9 | 173.5 | 202.0 |
| C | 6.8 | 5 | 200.0 | 262.7 | 60.5 | 68.6 |
| D | 6.8 | 5 | 200.0 | 263.7 | 31.0 | 44.0, 1 killed |
| D | 5.4 | 5 | 200.0 | 266.2 | 32.1 | 40.1 |
| E | 6.8 | 5 | 200.0 | 263.6 | 28.8 | 36.8 |
| E | 5.4 | 5 | 200.0 | 264.1 | 31.3 | 38.5, 1 killed |

Over byte slices a call took well under the interval,
and every build with a gap of one interval made 25 calls in the 5 s, against 5 under 006;
the collector's time by the runtime's estimate was at most 0.01 s a run, 0.2% of one processor.
Over the heap of pointers A and B also made 25 calls,
and the collector took 1.19 to 1.24 s of the 5 s by the runtime's estimate, about 24% of one processor,
against 0.81 to 0.95 s for the same load with no guard, which collects more because nothing is rejected.
C made 7 to 8 calls and took 0.46 to 0.50 s; D and E made 3 to 4 and took 0.25 to 0.32 s, as 006 did with 4 to 5.
With the gap at least 20 times the last call,
the calls over that heap come about as far apart as under 006, and so does the throughput.

The steady load of plan 004, byte slices, paced at 200 MiB/s with a margin of 20%:
under 006 it got 49.0 to 49.1 MiB/s, and in shadow 49% of its requests were false rejections;
under D and E it got 199.6 to 200.0 MiB/s, and in shadow its false rejections were 0.0% on 6.8 and 0.3% on 5.4.
Flat out it got 263.7 to 266.0 MiB/s against 79.7 to 80.6.
At a margin of 50% nothing changed: 19.4 MiB/s flat out and 3.1 to 3.3 paced, under every build.

### Kills

The burst that does not fit, retained growth and the free heap in pieces, enforced, on both kernels.

| Build | Cells | Runs a cell | Killed |
|---|---|---|---|
| A | the 2 of `burst` | 50 | 0 |
| A | the 16 of `retain`, `frag` and `fragcredit` | 20 | 0 |
| D | all 18 | 20 | 0 |
| E | all 18 | 59 | 0 |

The 59 runs of E are two batches of the same build under `-gate`, 20 and 39.
These cells run with the default margin of 20%, but the two of `fragcredit` beside a sibling, which set 5%.
No kill in 59 runs puts the one-sided 95% upper bound on the kill rate of a cell at 4.95%.

The steady load over a heap of pointers, flat out, is the one enforced cell that was killed, and under every rule:
1 run of 10 on 6.8 and 2 of 5 on 5.4 under 006, 1 of 10 on 5.4 under A, 1 of 5 on 6.8 under D, 1 of 5 on 5.4 under E.

### The sweep

False rejections of the burst that fits, in shadow, over 10 runs of about 196 requests each.

| `GOMEMLIMIT` | Margin | 006, 6.8 | A, 6.8 | E, 6.8 | 006, 5.4 | A, 5.4 | E, 5.4 |
|---|---|---|---|---|---|---|---|
| 75% | 10% | 29.1% | 19.8% | 14.8% | 26.1% | 16.6% | 11.7% |
| 75% | 15% | 43.4% | 33.4% | 21.8% | 35.5% | 26.8% | 17.9% |
| 75% | 20% | 57.1% | 43.7% | 36.3% | 52.2% | 37.2% | 34.8% |
| 80% | 10% | 21.6% | 15.3% | 7.1% | 15.6% | 8.9% | 6.3% |
| 80% | 15% | 29.2% | 17.7% | 12.8% | 23.6% | 18.0% | 14.4% |
| 80% | 20% | 42.9% | 30.1% | 24.6% | 38.3% | 22.7% | 17.0% |
| 85% | 10% | 11.9% | 10.4% | 3.2% | 11.2% | 6.4% | 4.0% |
| 85% | 15% | 18.7% | 14.6% | 8.3% | 16.4% | 3.4% | 7.4% |
| 85% | 20% | 27.5% | 19.3% | 17.9% | 23.6% | 16.0% | 14.1% |

The burst that does not fit was not killed in any of its 10 runs, in any pair, under 006, A or E, on either kernel.
Under E each of the nine pairs then ran 49 more times under `-gate`, at `639154c`, with no kill on either kernel:
none in 59 runs of any pair, an upper bound of 4.95% as above.

### The guard's runs of plan 003

`kerneltest/guest/vm.sh guard unhelpful stall burst` at `639154c`, once on each kernel, each run in a scope of 2 GiB,
against [the same runs under 006](2026-11-29-guard-with-bound-spare.md).

16 goroutines of 64 MiB for 150 s through `Reserve`: admissions, and the widest gap between two admissions.

| Kernel | Terms | Calls | 006 | E |
|---|---|---|---|---|
| 5.4 | `GOMEMLIMIT` and bound | off | 1473, 2 min 0 s | 353, 1 min 28 s |
| 5.4 | `GOMEMLIMIT` and bound | on | 13528, 1.06 s | 15697, 0.72 s |
| 5.4 | scope's limit only | off | 14040, 100 ms | 57, 2 min 12 s |
| 5.4 | scope's limit only | on | 8286, 1.05 s | 10132, 0.62 s |
| 6.8 | `GOMEMLIMIT` and bound | off | 386, 2 min 24 s | 365, 2 min 24 s |
| 6.8 | `GOMEMLIMIT` and bound | on | 7711, 1.06 s | 10133, 0.60 s |
| 6.8 | scope's limit only | off | 14080, 316 ms | 14174, 443 ms |
| 6.8 | scope's limit only | on | 9143, 1.02 s | 10412, 0.61 s |

With the calls on, a waiting `Reserve` waited 0.72 s at most, where it waited about a second under 006:
a call that helped leaves the gap at one interval, and the waiter's call no longer waits out the stale age.
With the calls off the guard makes none under either rule,
and the line stalled in some runs and not in others, as before.

With buffers of 128 MiB held 20 s, so that a call cannot help:
54 admissions and a widest gap of 26.4 s on both kernels with the calls on, against 45 and 31 s under 006;
18 admissions and 2 min 0 s to 2 min 24 s with them off.

How far the runtime grew beyond what was made in one tick, as a share of the total:
in the burst part at most 0.12% in 23 of the 24 cells, and 12.5% in one on 6.8, 16 goroutines of 64 MiB at 100 ms;
in the stall part with the calls on, up to 12.5% with `GOMEMLIMIT` and 18.8% with the scope's limit only on 6.8,
8.3% and 12.5% on 5.4.
At the 99th percentile it was 0.00% with `GOMEMLIMIT` and 3.13% with the scope's limit only, on both kernels,
where it was at most 0.01% under 006.

## Conclusion

- A gap of one interval alone, build A, gives the throughput back,
  200 of 200 MiB/s over byte slices and 171 over pointers,
  and over a heap that is all live it takes 67% to 69% of a 300m quota for calls that cannot help.
- Calling on the estimated garbage, build B, ends those calls: 6 in 3 minutes, from the net.
  Its price is a dropped cache that `TryReserve` finds only when the net asks, 30 to 33 s later.
  A net of 5 s found it in 5 s and took 7.2% to 7.5% of the quota over 192 MiB all live, against 4.3%.
- A gap of at least 20 times the last call keeps the calls over a heap of pointers as far apart as the stale age did,
  and that load keeps the throughput it had under 006, about 30 of 200 MiB/s.
- With the doubling stopped at 2 minutes, a cache dropped after calls that did not help waited up to 114 s.
  Stopped at 30 s it waited 20 to 30 s, by `Reserve` as by `TryReserve`,
  and the calls over 768 MiB all live took 7.5% to 11.5% of the quota, against 47% to 56% under 006.
- Build E against 006, on both kernels:
  the calls over a heap that is all live fall from 111 to 140 in 3 minutes to 6,
  and the scope's share of its quota from 22% to 28% to 4% to 5% in 256 MiB;
  the paced steady load over byte slices gets 99.8% to 100% of its 200 MiB/s,
  with at most 0.3% false rejections, against 49 MiB/s;
  no enforced run of the kill parts was killed in 59;
  and a request by `TryReserve` after a dropped cache waits about 30 s, where it waited about 1 s.
- A `Reserve` that waits while buffers are made and dropped is not held longer under E:
  its widest gap between two admissions was 0.6 to 0.7 s, against about 1 s under 006.
- In the sweep under E, `GOMEMLIMIT` at 85% with a margin of 10% is the one pair
  that kept the false rejections of the fitting burst at or under 5% on both kernels, 3.2% and 4.0%.
  The pair of the defaults, 85% and 20%, had 17.9% and 14.1%.
  With no kill in 59 runs of any pair, it is also the one pair that meets both of plan 007's bounds,
  and by 1 to 2 points, less than like cells of the sweep differ by.
  The kills do not tell the pairs apart; the choice of the defaults is the owner's.

## Limits

- Guests under QEMU with KVM, 2 processors; one process in a scope, so the jitter between processes was not exercised.
- Few runs: 2 to 8 valid runs for an all-live cell, 2 to 6 for a dropped cache, 5 or 10 for a throughput.
  The sweep's false rejections vary by several points between like cells:
  under A on 5.4, 3.4% at a margin of 15% against 6.4% at 10%.
- The all-live runs the kernel killed while the probe built its heap, before the first request, are left out;
  that happened under every build, in up to all 4 runs of a cell, and the cells were run again.
- The share of the quota is the scope's whole usage, the probe's work included;
  no run without a guard was made to subtract.
  The runtime's own figure for the collector, `/cpu/classes/gc/total`, was not used for it:
  under throttling it exceeded the scope's whole usage, 69 to 82 s against 26 to 31 s under 006 in 1 GiB.
- Over the heap of pointers the collector's time is the load's collections and the calls together,
  and the two were not told apart.
- B, B5 and C ran on 6.8 only, as did the all-live heap and the dropped cache under A;
  D was not run over the all-live heap of 1 GiB.
- At a margin under 20% the only loads judged for kills were the sweep's burst and the two cells of `fragcredit` at 5%:
  retained growth and the free heap in pieces were not run at a margin of 10% or 15%.
  Two processes in one cgroup were not run under any build here.
- The guard's runs of plan 003 ran once on each kernel under E.
  Why the runtime's growth beyond what was made rose to 3.13% at the 99th percentile,
  with the scope's limit only, was not looked at.
- The kills of the steady load over pointers, flat out, came under every rule and their cause was not looked at.
- Why the fitting burst is rejected less under E than under A was not looked at.
- The wait after a dropped cache is that of a program that allocates nothing more;
  one that keeps allocating collects sooner, and that was not measured.
- The gap of 20 times the last call has no upper bound:
  a call of more than 1.5 s spaces the calls by more than 30 s.
  The longest heap here was 768 MiB, and the time of its calls was not recorded.
