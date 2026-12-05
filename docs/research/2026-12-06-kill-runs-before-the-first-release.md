# The kill runs before the first release

- Date: 2026-12-06
- Kind: measurement on real kernels
- Kernels: 6.8.0-151-generic, Ubuntu 24.04 guest, cgroup v2; 5.4.0-216-generic, Ubuntu 20.04 guest, cgroup v1;
  each under QEMU with KVM, 4 GiB, 2 processors, no swap, one guest at a time
- Go: 1.26.8, the probe built without cgo and copied in
- Revision: the library, the probe and the cells of `be7bc52`;
  the library is that of `ecd9fc2`, to which `be7bc52` adds a guest script and a plan

## Question

Acceptance criterion 4 of the [specification](../spec.md) judges the kill rate on 59 runs before the first release:
59 runs without a kill put the rate under 5% with 95% confidence.
The last 59 were run by [plan 007](../plans/007-shorter-gap-between-calls.md)
([report](2026-11-29-calls-to-return-memory.md)).
The rules of the guard's own calls to return memory changed after it,
and the rule as built by [plan 019](../plans/019-one-gap-with-a-ceiling.md) had not been run on 5.4.

Is any enforced run of the loads that plan 007 gated killed under the rules as they stand, on either kernel?
And is the configuration of the first consumer killed more often than [plan 009](../plans/009-pressure-level-and-reclaim.md) found it
([report](2026-11-30-pressure-level-and-reclaim.md))?

[Plan 022](../plans/022-kill-runs-before-the-first-release.md) names the loads and how the runs are read;
it was written before any run.

## Method

`kerneltest/guest/vm.sh oom` on each guest; each run is the probe in a new transient systemd scope.
A run counts as killed when the kernel's `oom_kill` counter rose during it.

- **The gate**: `oom -n 59 -gate burst retain frag sweepgl=0.85 sweepm=0.2 sweep`.
  Each enforced cell runs up to 59 times and stops at its first kill; a cell without the guard runs once.
  - `burst`: about three quarters of the limit asked for at once, in 256 MiB and in 512 MiB.
  - `retain`: buffers kept under `GOMEMLIMIT` at 90%, alone in 256 MiB and beside a sibling, with `GOGC` at 100 and off.
  - `frag`: 96 MiB kept beside as much free heap, in pieces and in one run, then a request of 80 MiB,
    with `GOMEMLIMIT` unset and at 85%, with the guard's own calls off, and the like in 512 MiB.
  - `sweep`: the burst at `GOMEMLIMIT` 85% and a margin of 20%, the default pair, alone.
- **The first consumer's configuration**: `oom -n 20 consumer`, without the gate.
  Two processes in one scope of 256 MiB, each with its own guard, bursting at once:
  with `GOMEMLIMIT` at 90% of the limit each, asking with `CanAllocate` alone and reserving;
  then with a share of 40% each and a margin of 5%.
- **60 more runs of `consumer` on 5.4**, by the owner's choice after the first 20, for the reason under Result.
  The part has no way to run one cell, so its four cells ran 60 times each.

The host's load average was 1.3 to 2.2 beside every run.
The guests counted 59 ticks of steal time in 48 minutes on 6.8, and 44 in 49 minutes and 18 in 19 minutes on 5.4.

| Run | Began, UTC | Took |
|---|---|---|
| 6.8, the gate | 2026-12-05 17:41 | 42 min |
| 6.8, `consumer`, 20 runs | 2026-12-05 18:24 | 6 min |
| 5.4, the gate | 2026-12-05 18:31 | 42 min |
| 5.4, `consumer`, 20 runs | 2026-12-05 19:13 | 6 min |
| 5.4, `consumer`, 60 runs | 2026-12-05 19:22 | 20 min |

## Result

### The gate

No enforced run was killed, on either kernel.

| Load | Enforced cells | Runs of each | Killed on 6.8 | Killed on 5.4 |
|---|---|---|---|---|
| `burst` | 2 | 59 | 0 | 0 |
| `retain` | 4 | 59 | 0 | 0 |
| `frag` | 8 | 59 | 0 | 0 |
| `sweep`, 85% and 20% | 1 | 59 | 0 | 0 |

That is 885 enforced runs on each kernel.
The cells without the guard ran once each and went as before:
the burst and retained growth were killed in every such cell,
and the free heap in pieces with `GOMEMLIMIT` unset was killed, on both kernels.

### The first consumer's configuration

Runs killed, of the runs made:

| Cell | 6.8 | 6.8, plan 009 | 5.4, first 20 | 5.4, 60 more | 5.4, all | 5.4, plan 009 |
|---|---|---|---|---|---|---|
| `GOMEMLIMIT` 90%, asking alone | 5 of 20 | 10 of 40 | 7 of 20 | 14 of 60 | 21 of 80 | 11 of 40 |
| `GOMEMLIMIT` 90%, reserving | 1 of 20 | 2 of 40 | 5 of 20 | 9 of 60 | 14 of 80 | 4 of 40 |
| shares of 40%, margin 5%, asking alone | 0 of 20 | 0 of 20 | 0 of 20 | 0 of 60 | 0 of 80 | 0 of 20 |
| shares of 40%, margin 5%, reserving | 0 of 20 | 0 of 20 | 0 of 20 | 0 of 60 | 0 of 80 | 0 of 20 |

The plan called a cell worse than before from 10, 5 and 1 of 20.
One cell met that: reserving at 90% on 5.4, with 5 of 20.
So the owner had that part run 60 times more, and every run is in the table.

- **Reserving at 90% on 5.4**: 14 of 80, 17.5%, with a 95% interval of 10.7% to 27.3%.
  Plan 009's 4 of 40 is 10%, with an interval of 4.0% to 23.1%.
  Against a rate of exactly 10%, 14 or more of 80 has a chance of 2.7%.
  Against plan 009's 40 runs as the sample they are, an exact test of the two gives 0.21, one-sided.
  The first 20 were the reason for the 60, so the 80 together lean high.
  The 60 alone are 9, 15%, with an interval of 8.1% to 26.1%:
  9 or more of 60 has a chance of 14% at a rate of 10%, and the exact test against the 40 gives 0.34.
- **Asking alone at 90% on 5.4**: 21 of 80, 26%, against 27.5% before.
- **The shares**: no run of 160 on 5.4 and of 40 on 6.8 was killed.
- **6.8**: every cell is at or under the rate of plan 009.

### An earlier run that does not count

The same gate and the same 20 runs of `consumer` were run on 6.8 with the library of `7251f43`,
from 2026-12-05 15:47 UTC, before two outside reviews led to changes in the library;
the guest script and the plan sat on top of it, as they do on the revision above.
It is not part of the result, since the library that is released is not the one it ran.
No enforced run of its gate was killed, in 59 of each of the 15 cells,
and `consumer` gave 2 of 20 asking alone, 1 of 20 reserving, and 0 of 20 for each cell with shares.
Nothing was run on 5.4 at that revision.

## Conclusion

- **The gate of criterion 4 is met on both kernels**:
  no enforced run of the burst that does not fit, of retained growth, of the free heap in pieces
  or of the sweep's burst at the default pair was killed in 59.
- **The configuration of the first consumer is killed about as often as before**, where it only asks:
  about a quarter of the runs on either kernel.
- **Reserving at 90% on 5.4 was killed in 17.5% of 80 runs, where plan 009 had 10% of 40.**
  The two are not told apart by these runs:
  the earlier rate lies inside the interval of this one, and this one inside the earlier.
  A rise is not shown and is not ruled out.
- **The shares the guide advises held**: 40% each with a margin of 5% was never killed, in 200 runs.

## Limits

- The rule that reads a cell as worse was written against plan 009's rate as if it were exact.
  It is an estimate from 40 runs, so the rule gives a false alarm more often than the 5% it names;
  with eight cells compared, one alarm is not rare.
- Why reserving at 90% might be killed more often on 5.4 was not looked for.
  Plan 019's gap between the guard's own calls, which grows while memory stays short, is the rule that had not run on 5.4;
  no run at an earlier revision was made beside these to tell.
- The 60 further runs were made after the first 20 were seen, and because of them.
  They are reported with them, and none is left out;
  a test of the 80 together is biased towards a rise, and the 60 are read alone beside it.
- The gate stops a cell at its first kill, and none was killed, so every enforced cell has its 59 runs.
- One guest of each kernel, 2 processors, 4 GiB; the kernels are those of the guests' images, not of a production node.
- The loads that are not judged for kills, the other pairs of the sweep, the stress test and the cost of the guard were not run.
- The memory controller enabled in place and the root that gains memory files,
  which the reviews' fixes follow, are tested on fixture trees and were not exercised by these loads.
