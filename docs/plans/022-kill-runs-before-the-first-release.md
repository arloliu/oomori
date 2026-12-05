# 022 — The kill runs before the first release

- Status: done

## Goal

Run the kill runs that the [specification](../spec.md) asks for before the first release, on both target kernels,
under the rules of the guard as they stand.

Acceptance criterion 4 judges the kill rate on 59 runs before the first release:
59 runs without a kill put the rate under 5% with 95% confidence.
The last 59 were run by [plan 007](007-shorter-gap-between-calls.md), on 2026-11-29.
Since then the rules for the guard's own calls to return memory changed:
the net's wait by [plan 011](011-net-calls-and-reclaim-gap.md)
and the one gap with a ceiling by [plan 019](019-one-gap-with-a-ceiling.md), which was not run on 5.4.

The owner chose the runs on 2026-12-05.

## Scope

In scope, on 5.4 and on 6.8:

- **Four loads under the gate**, 59 runs of each enforced cell, a cell stopped at its first kill:
  - `burst`: the burst that does not fit, in 256 MiB and in 512 MiB;
  - `retain`: retained growth, alone and beside a sibling, with `GOGC` at 100 and off;
  - `frag`: the free heap in pieces and in one run, with `GOMEMLIMIT` unset and at 85%,
    with the guard's calls off, and in 512 MiB;
  - `sweep`: the burst at `GOMEMLIMIT` 85% and a margin of 20%, the default pair, and no other pair.
- **The configuration of the first consumer**, `consumer`, 20 runs of each cell and no gate:
  two processes in 256 MiB with `GOMEMLIMIT` at 90% each, asking alone and reserving;
  then with a share of 40% each and a margin of 5%.
- **The guest script**: `sweep` takes the pairs to run, so that one pair can be run alone.

Out of scope:

- The other pairs of the sweep, and the loads that are not judged for kills.
- A change to any rule of the guard: a cell that is killed is reported, and the owner decides.
- The stress test and the cost of the guard, which plan 019 confirmed.

## Steps

- [x] The guest script runs one pair of the sweep.
- [x] The runs on 6.8.
- [x] The runs on 5.4.
- [x] The report, and the design where a figure changes.

## Verification

Written before the runs.

- **The gate.**
  No run of an enforced cell is killed, as under plan 007.
  A cell that is killed has failed the criterion; its count is reported and nothing is run again to clear it.
- **The first consumer's configuration** is read against [plan 009](009-pressure-level-and-reclaim.md),
  which is a comparison and not a gate: that configuration was killed before.
  A cell is worse than before where a count this high has a chance under about 5% at the earlier rate:

  | Cell | Before | Worse from |
  |---|---|---|
  | `GOMEMLIMIT` 90%, asking alone | 11 of 40 on 5.4, 10 of 40 on 6.8 | 10 of 20 |
  | `GOMEMLIMIT` 90%, reserving | 4 of 40 on 5.4, 2 of 40 on 6.8 | 5 of 20 |
  | shares of 40%, margin 5%, either way | 0 of 20 on each | 1 of 20 |

- The report names the commit that was measured, the guests, and the host's load beside each run.

## Outcome

- **Run** at `be7bc52`, whose library is that of `ecd9fc2`, on both kernels
  ([report](../research/2026-12-06-kill-runs-before-the-first-release.md)).
- **The gate is met**: no enforced run of the 15 cells was killed in 59, on 6.8 and on 5.4.
- **The first consumer's configuration**, asking alone at `GOMEMLIMIT` 90%, was killed about as often as before:
  5 of 20 on 6.8 and 21 of 80 on 5.4.
  The shares of 40% with a margin of 5% were never killed, in 200 runs.
- **One cell met the rule for worse**: reserving at 90% on 5.4, with 5 of 20.
  The owner had the part run 60 times more: 9 of the 60, and 14 of 80, 17.5%, where plan 009 had 4 of 40.
  The two are not told apart, and a rise is not ruled out; its cause was not looked for.
- **Differs from the plan**:
  - The 60 further runs of `consumer` on 5.4, of all four cells, since the part runs no cell alone.
  - The rule for worse took plan 009's rate as exact, which it is not;
    the report reads the cell by an interval and an exact test as well.
  - A first run on 6.8, with the library of `7251f43`, does not count: the library changed after two outside reviews.
    The report gives its figures.
- The design has the figures where it names these cells.
