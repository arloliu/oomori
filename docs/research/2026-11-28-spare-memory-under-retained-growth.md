# Spare memory under retained growth, a free heap in pieces, and two processes

- Date: 2026-11-28
- Kind: measurement on real kernels
- Kernels: 5.4.0-216-generic, Ubuntu 20.04 guest; 6.8.0-151-generic, Ubuntu 24.04 guest;
  both under QEMU with KVM, 4 GiB, 2 processors, no swap
- cgroup: v1 in the hybrid layout on 5.4, v2 on 6.8;
  for two processes, also v2 on 5.4 and v1 on 6.8
- Go: 1.26.8, the probe built without cgo and copied in
- Revisions: the rule of plan 004 at `5037cbe`;
  the free heap alone at `ff14f8a` on the branch `exp/spare-heapfree`, the same rule as `81885aa`;
  no spare at `93b6823` on the branch `exp/spare-none`;
  the free heap in pieces at `cb7d813` and `4621d18`, and two processes at `4621d18`

## Questions

Plan 006:

1. Does the rule of plan 004, which counts the free heap and, under `GOMEMLIMIT`, `objects − live` as spare, over-admit a heap that keeps what it allocates?
   `live` is what the last collection marked, so every object made since counts in `objects`, kept or not.
2. If it does, what do the free heap alone and no spare at all cost on the loads of plan 004?
3. Does a free heap of enough bytes hold one large allocation when it is in pieces?
4. Two guarded processes in one cgroup were killed far more often on 5.4 than on 6.8 in plan 004:
   is it the kernel or the version of cgroup?

## Method

`kerneltest/guest/vm.sh oom PART...` runs `kerneltest/guest/oom.sh` as root in the guest, as in the
[kill-rate report](2026-11-28-oom-kill-rates.md); a run counts as killed when `oom_kill` in `/proc/vmstat` rose during it.

- Retain: 4 goroutines allocate buffers of 4 to 8 MiB, write them and keep every one, for 5 s,
  with `GOMEMLIMIT` at 90% and `GOGC` at 100 and off;
  in a scope of 256 MiB, and in one of 512 MiB beside a sibling that holds 256 MiB, where the cgroup is the tighter term;
  without the guard and enforcing; 20 runs each, under each of the three rules.
  Then a kept share that fits: 2 goroutines keep half of their buffers of 2 to 4 MiB, paced to 40 MiB/s,
  `GOMEMLIMIT` at 85%, without the guard and in shadow.
- Cost: plan 004's fitting burst at `GOMEMLIMIT` 85% with margins of 10% and 20%,
  its steady load paced to 200 MiB/s with a margin of 20%, and its burst that does not fit; 10 runs each.
  The whole sweep of plan 004 under the free heap alone, 10 runs each.
- Pieces: in a scope of 256 MiB, 96 MiB kept in pieces of 256 KiB beside 96 MiB dropped and collected with `runtime.GC()`,
  then one request of 80 MiB, written once admitted.
  The dropped pieces lie between the kept ones, or all after them;
  `GOMEMLIMIT` unset and at 85%; without the guard and enforcing, under the free heap alone;
  enforcing also with `WithoutFreeOSMemory`; 20 runs each.
- Two processes: the part of the kill-rate report under the free heap alone, 50 runs each,
  on each kernel under its own version of cgroup and under the other one.
  The other version ran on a copy-on-write overlay of the same guest's disk,
  booted with `systemd.unified_cgroup_hierarchy` set to 0 on 6.8 and to 1 on 5.4.

## Result

### Retained growth

Kills, of 20 runs on 6.8 and on 5.4:

| `GOGC`, where | Without the guard | Plan 004's rule | Free heap alone | No spare |
|---|---|---|---|---|
| 100, own scope | 20, 20 | 0, 0 | 0, 0 | 0, 0 |
| 100, beside the sibling | 20, 20 | 0, 0 | 0, 0 | 0, 0 |
| off, own scope | 20, 20 | 11, 9 | 0, 0 | 0, 0 |
| off, beside the sibling | 20, 20 | 14, 9 | 0, 0 | 0, 0 |

Under plan 004's rule with `GOGC` off, 43 of 80 guarded runs were killed, 54%, with a one-sided 95% upper bound of 63%.
Under the free heap alone none of 160 guarded runs was killed, an upper bound of 1.9%, and the same under no spare.
On 6.8 beside the sibling the kernel killed the sibling and the probe exited with 143; on 5.4 it killed the probe.
A rejection before the first collection showed why:
`/gc/heap/live` read 0, the heap held 181 MB of objects, all kept,
and the guard counted them as spare, with a budget of 183 MB in a scope of 256 MiB.
With `GOGC` at 100 the runtime collected often enough in this load that `live` stayed close to the kept heap;
the runs started from an empty heap, so they do not show the rule safe with a large live heap and `GOGC` at 100.
Guarded runs that lived kept 172 to 175 MiB by the end under every rule, and were admitted at 30 to 35 MiB/s.

The kept share that fits never reached the budget: no rule rejected a request, and no run was killed.

### Cost

False rejections of the fitting burst, as a share of its requests, and the paced steady load, on 6.8 and 5.4:

| Case | No spare | Free heap alone | Plan 004's rule, from its report |
|---|---|---|---|
| burst, `GOMEMLIMIT` 85%, margin 10% | 58%, 58% | 13%, 7.6% | 0%, 0% |
| burst, `GOMEMLIMIT` 85%, margin 20% | 82%, 80% | 30%, 24% | 0.9%, 1.2% |
| steady at 200 MiB/s, margin 20%: false rejections in shadow | 76%, 76% | 49%, 49% | 0%, 0% |
| steady at 200 MiB/s, margin 20%: admitted enforcing | 49, 49 MiB/s | 49, 49 MiB/s | 200 MiB/s |
| burst that does not fit, 256 MiB: admitted | 191, 195 MiB/s | 166, 157 MiB/s | 158 MiB/s |

No enforcing run was killed.
Under the free heap alone the whole sweep, on 6.8 and 5.4:

| `GOMEMLIMIT` | Margin 10% | Margin 15% | Margin 20% |
|---|---|---|---|
| 75% | 28%, 22% | 46%, 40% | 54%, 53% |
| 80% | 19%, 18% | 30%, 30% | 43%, 41% |
| 85% | 12%, 11% | 20%, 17% | 27%, 25% |

None of the 90 bursts that do not fit was killed on either kernel, an upper bound of 3.3% on each and 1.7% together;
they were admitted at 119 to 168 MiB/s.
No pair passes the gate of 5% false rejections; the fewest are at 85% with a margin of 10%.

Why the steady load is held to 49 MiB/s under the free heap alone was looked at once, on the development machine,
in a user scope of 256 MiB with `GODEBUG=gctrace=1`:
the guard's calls to `debug.FreeOSMemory` came every 1.1 s, each a forced collection from about 173 MB to the live 128 MB.
The calls helped, so their gap did not grow, but it does not fall below the stale age, 1 s at the default interval;
each call frees about 45 MB of garbage, which bounds the load to about 45 MiB/s.

### A free heap in pieces

Kills, of 20 runs on 6.8 and on 5.4:

| `GOMEMLIMIT`, free heap | Without the guard | Enforcing | Enforcing, `WithoutFreeOSMemory` |
|---|---|---|---|
| unset, in pieces | 20, 20 | 0, 0 | 20, 20 |
| unset, in one run | 0, 0 | 0, 0 | 0, 0 |
| 85%, in pieces | 0, 0 | 0, 0 | |
| 85%, in one run | 0, 0 | 0, 0 | |

The first two columns were run twice, at `cb7d813` and `4621d18`, with the same kills.

Without the guard, the free heap in one run held the request: the cgroup's usage grew by less than 0.2 MB.
In pieces, the runtime mapped 84 MB more for it, and every run with `GOMEMLIMIT` unset was killed.
With `GOMEMLIMIT` at 85%, the runtime returned 62 to 65 MB of the pieces itself as it grew,
and the usage grew by 19 to 22 MB.
Enforcing with `GOMEMLIMIT` at 85%, the guard rejected the request in every run:
the Go runtime layer left less room than 80 MiB.
Enforcing with `GOMEMLIMIT` unset, the guard admitted it in every run,
but had called `debug.FreeOSMemory` before it in both shapes,
since the room was less than the heap could give back:
the free heap read 0 and 104 MB was released, so the usage grew by the 84 MB the request took, and that fit.
Without those calls the free heap in pieces counted as room, the request was admitted, the runtime mapped more,
and all 40 runs were killed, an over-admission of the whole request.

### Two processes

Kills of the two processes in one scope of 256 MiB, of 50 runs, with the one-sided 95% bounds:

| Kernel, cgroup | Without the guard | Guarded: kills, bounds, both together MiB/s | Shares of 40% and a margin of 5% |
|---|---|---|---|
| 6.8, v2 | 50 | 3, 1.7% to 15%, 89 | 0 |
| 6.8, v1 | 50 | 1, 0.1% to 9.1%, 89 | 0 |
| 5.4, v1 | 50 | 24, 36% to 61%, 151 | 0 |
| 5.4, v2 | 50 | 18, 25% to 49%, 166 | 0 |

The kernel, not the version of cgroup, decides how often the pair is killed:
5.4 kills it under either version, 6.8 seldom does under either.
On 5.4 the guards let the pair through at almost twice the rate of 6.8, under either version;
why was not looked at.
With the shares none of the 200 runs was killed, an upper bound of 1.5%.

## Conclusion

1. Plan 004's rule over-admits a heap that keeps what it allocates:
   with `GOGC` off, `live` stays 0 until the first collection, every kept object counts as spare,
   and 54% of the guarded runs were killed.
   It was not shown safe with `GOGC` at 100 either, only not killed from an empty heap.
2. The free heap alone and no spare kill no run of this growth.
   The free heap alone costs much of what plan 004's rule had removed:
   no pair of the sweep passes the gate on false rejections, and the paced steady load gets a quarter of its throughput,
   bound by the least gap between two calls to return memory.
3. A free heap in pieces does not hold one large allocation.
   The guard was not over-admitted by it here only because it returned the free heap before the request,
   or because `GOMEMLIMIT` left too little room to admit it;
   with `WithoutFreeOSMemory` and `GOMEMLIMIT` unset, every run was over-admitted by the whole request and killed.
4. Two guarded processes in one cgroup are killed in 36% to 48% of runs on 5.4 and 2% to 6% on 6.8, under either version of cgroup.
   Neither passes the gate of 5% with confidence; with each process's share of `GOMEMLIMIT`, none of 200 was killed.

## Limits

- 20 runs for each cell of retain and pieces, 10 for the cost and the sweep.
- Retain started from an empty heap; a large live heap with `GOGC` at 100 was not tried.
- The kept share that fits never reached the budget, so it judged no rule.
- The gap of the calls to return memory was looked at on the development machine only, in one run.
- Pieces of 256 KiB only, and one request of 80 MiB.
- The overlay guests differ from the clean ones only in the kernel's command line;
  the cause of the difference between the kernels was not looked at.
