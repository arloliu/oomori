# 024 — What a user needs before v1.0.0

- Status: done

## Goal

Close the gaps a user of the library meets between v0.1.0 and a v1.0.0 that freezes the API,
as far as the repository can close them, and write down the ones it cannot where a release will find them.

A review of v0.1.0 from the side of a program that calls oomori, on 2026-12-06, found these:

1. Nothing says what a release promises to keep: the API, the defaults, the statistics, the environment variable,
   the Go version and the kernels.
2. The README offers "any container environment" and names Podman,
   while the [design](../design.md) marks three environments as not run and never to be run.
   A user does not see that.
3. Linux is run on amd64 only; arm64 is compiled and never run.
4. A release has no written steps, and the kernel tests run outside the workflow.
5. A bound is compared with a usage that is not the process's alone, and on Linux the guide does not say with which.
   The README's own example of a bound of `512Mi`, run in a login session whose cgroup uses more than that,
   gives a guard with no room.
6. An invalid option or a bad `OOMORI_MEMORY_LIMIT` cannot be told from a failed read.
   The README's fallback, `Unlimited` when `New` fails, then turns the guard off for a mistyped value,
   which the documentation says is never ignored.
7. A memory controller enabled while the guard runs is tested on fixture trees and on no real kernel.
8. There is no word on how to report a vulnerability, in a library that parses kernel files.
9. No program has used a release yet: v0.1.0 is of the same day.
10. The runs on real kernels that the specification asks for are on 5.4 and 6.8;
    of a newer kernel there are observations of a host on 6.17 and the unit tests.
11. One cell of the kill runs is not settled:
    two processes that reserve with `GOMEMLIMIT` at 90% of the limit each, on 5.4.

The owner asked for this plan on 2026-12-06 and chose two things in it:
a named error for an invalid setting,
and that the branch is pushed and its pull request opened, and not merged before the owner has read it.

## Scope

In scope, by the number of its gap:

- **Compatibility (1).**
  A section of the [guide](../guide.md), and one line of the README that links it, saying what holds from v1.0.0.
  - **Kept until a new major version:**
    the exported names and their signatures;
    what the Godoc says a function, a method, an option, a constant or a field of the statistics means;
    that the named errors match with `errors.Is`;
    the name of `OOMORI_MEMORY_LIMIT`, and that a value accepted today stays accepted with the same meaning;
    the values and the names of the three levels, and of the states there are;
    the three values of `Tightest` that are not a path.
  - **Can be added in a minor release:**
    a function, a method, an option, an error, a field of `MemoryStats`, `CgroupStats` or `Reclaimed`, and a state.
    So a program writes those structs with field names and gives a `switch` over a `State` a default.
  - **Can change in a minor release, named in the changelog:**
    a default, and what the guard does on its own between the calls:
    when it samples, when it returns memory, how long it waits between two such calls.
    The text of an error, and the order and the timing of what `Stats` reads, are promised in no release.
  - **A fix** of behaviour that differs from its documentation can come in any release.
  - **The Go version**: the minimum is the `go` directive of `go.mod`, and it rises only in a minor release.
  - **The kernels**: the runs of the specification's acceptance are made on Linux 5.4 and 6.8.
  - **Before v1.0.0** a minor release can break any of these, and the changelog says where it does.

  These are the author's choices and each is the owner's to overturn.
  They go into the guide and into the design's table of decisions made in review.
  The specification's decision log gets its line when the owner has read them, with the pull request,
  and the steps of a release make that reading a condition of v1.0.0.
  What is frozen has to be right first, in two places:
  the Godoc of the three levels says when a level is entered and not that it is left past the hysteresis,
  and the option table of the guide leaves out that a fraction which rounds to 1 is refused.
- **A named error for an invalid setting (6)**, the owner's choice of 2026-12-06,
  which the specification's decision log records.
  `ErrInvalidConfig` means a setting the caller supplied to oomori, and nothing the kernel or the machine reports.

  | Path | Wraps it |
  |---|---|
  | a nil option, an option that refuses its value, a stale age under one interval, in `configure` | yes |
  | a value of `OOMORI_MEMORY_LIMIT` that is not a size, in `envBound`, for `New`, `TotalMemory` and `AvailableMemory` | yes, once |
  | `New` on a platform without a reader, with a bad option or a bad value | yes: the settings are checked first, as today |
  | `TotalMemory` and `AvailableMemory` on a platform without a reader | no: `errors.ErrUnsupported`, and the value of the variable is not checked, as today |
  | a failed first sample: a file, a resolution, cgroup v1 with `memory.use_hierarchy` of 0, the machine | no |
  | `Unlimited` | never fails: it reads no variable |

  Its text starts with `oomori:` as the other errors do.
  The fallback around `New` in the README, the guide and `example_test.go` returns that error and falls back on any other.
- **The environments as they were run (2, 3, 10).**
  The README and the guide keep what oomori is built for, and name beside it what the cgroup readings were run in
  and what was not: rootless Docker, a kubelet on Docker and Podman on cgroup v1, from the design.
- **What a bound is compared with (5).**
  The guide says it for Linux, in three cases:
  the working set of the process's own cgroup, everything charged to that cgroup, where that level gives a reading;
  the working set of the lowest level above it that gives one, where its own does not;
  and the used memory of the machine where no level does.
  It is not a limit on the memory of the process alone.
  The README's example and `ExampleNew` say that the bound is for a container.
- **Linux arm64 in the workflow (3).**
  A job `linux-arm64` on the runner `ubuntu-24.04-arm` runs `make test`: the unit tests with the race detector.
  The guests of the kernel tests stay on amd64.
  The documents that say what the workflow runs today are brought in step:
  the README, the guide, the design and the rules.
  A released section of the changelog, a finished plan and a research report are not edited.
- **The steps of a release (4, 9)**, in `.agents/rules/500-workflow.md`, in order:
  what changed since the last release, and what each kind of change owes before a release by the rules there are:
  a parser its fuzz target, the query path its benchmarks, what a sample costs the cost runs,
  a rule of the guard 20 kill runs on each target kernel and the cost runs, by the specification;
  the cost runs are named by the report that last confirmed the cost;
  the changelog moved under the version and its date;
  the commit that is released, which is that one, and its workflow run;
  an annotated tag on that commit, pushed, and read back from the remote before `make update-pkg-cache`.
  And what v1.0.0 waits for beyond those:
  the owner has read the compatibility section, and the specification's decision log has it;
  the first consumer has run a release under its own load, by the owner's word;
  and private reporting of vulnerabilities is enabled on the host.
- **`SECURITY.md` (8)**: which versions get a fix, what is of interest,
  and that a report goes through the host's private reporting.
  It holds no name and no address.
  Private reporting is off on the repository today, read on 2026-12-06, and enabling it is the owner's:
  the gap stays open until then, the Outcome says so, and the steps of a release hold v1.0.0 for it.
- **The controller enabled under a running guard (7)**, on 6.8, whose guest runs cgroup v2:
  a part `controller` of `kerneltest/guest/guard.sh`, with the probe's `watch` mode at an interval of 100 ms.
  It runs one rule of the design's two that are tested on a fixture tree only:
  a level whose `cgroup.controllers` does not list `memory` gains the controller and a limit while the guard runs.
  It runs it in two views:
  - **from the host's mount**: an empty parent with a limit of 384 MiB that passes no controller down,
    and the probe in its child;
  - **from the root of a cgroup namespace**, on a cgroup mount of its own in place of the host's, as a container has it:
    the same child is the root the probe sees, and the parent is not visible.

  The 5.4 guest runs cgroup v1, where a level has no controller to enable.
  A research report holds the result, and the design's label changes with it.

Out of scope, with the gap it leaves:

- **The other rule of the two (7)**: a level taken for the real root, which listed `memory` and had no `memory.max`,
  is looked at again.
  A level other than the real root is in that state only between two steps of a resolution,
  while its parent switches the controller off and on,
  so a run needs the resolver of a running guard held between its steps.
  It stays tested on a fixture tree, and the design says so.
- **A program that has used a release (9).**
  It is the owner's to arrange with the first consumer; the steps of a release hold v1.0.0 for it.
- **A third kernel (10).**
  The [specification](../spec.md) names the target kernels, and adding one is the owner's decision.
  The compatibility section says which kernels are run.
- **The cell that is not settled (11).**
  The owner accepted it on 2026-12-06, in the specification's decision log; the kill rate is the last of the priorities.
- **What the owner has decided**: no push of the level, no coordination across processes,
  and a `Reserve` that waits until its context is done for a request that never fits.
- **A release.**
  This plan tags nothing.

## Steps

- [x] `ErrInvalidConfig`, its tests, and the fallback in the README, the guide, the examples and the Godoc;
      the changelog, the specification's decision log, and the design's row on the named errors.
- [x] The compatibility section, the Godoc of the levels, the option table, and the design's table of decisions.
- [x] The environments as run, and what a bound is compared with, in the README and the guide.
- [x] `SECURITY.md`, and the steps of a release in the workflow rule.
- [x] The arm64 job, and the documents that say what the workflow runs.
- [x] The part `controller` of the guest script, its run on 6.8, the report and the design.

## Verification

- `make lint` and `make test` pass, and `go vet` passes for Windows, macOS and FreeBSD as the workflow runs it.
- `go doc -short .` gains `ErrInvalidConfig` and nothing else.
- **`ErrInvalidConfig`**, by tests that fail when a row of its table changes:
  every option that refuses a value, a nil option, a stale age under one interval
  and each kind of bad value of the variable match it,
  from `configure`, from a guard and from the two functions' reading of the terms;
  a bad value is wrapped once;
  a failed first sample and a failed read of the machine do not match it;
  on a platform without a reader `New` matches it for a bad setting;
  that the two functions return `errors.ErrUnsupported` there is read from the code, which no test on Linux reaches;
  `Unlimited` succeeds with a bad value in the environment.
- The benchmarks of the query path allocate nothing, as before: no query path is touched.
- Every job of the workflow passes on the commit that is pushed, `linux-arm64` among them;
  the run is read by its commit, not by its branch.
- **The steps of a release** are read against five releases:
  one of documents only, one with a parser corrected, one where a sample reads its files another way with no rule changed,
  one with a rule of the guard changed, and v1.0.0.
  For each the steps name what is run, what was accepted and is not run again, and the commit that is tagged.
- **The controller**, written before the run was read.
  The script prints, before it starts the probe, what the parent passes down and that the child has no `memory.max`,
  and in the second view the cgroup mount and the cgroup the probe sees.
  It waits for the probe's `READY` no longer than 5 s, changes the cgroup 3 s later,
  and prints when it did, by the guest's time since boot; `READY` is looked for every 50 ms.
  The probe asks the guard's statistics once in an interval and prints a line
  when the state, the total, the tightest term, the number of levels or the last error changes.
  A view passes when all of these hold:
  - the first line is printed before the change and reads:
    in the first view a total of 384 MiB and the parent as the one level;
    in the second the memory of the machine and no level;
  - the next line reads a total of 320 MiB and lists the process's own level with a limit of 320 MiB,
    which only the limit written to that level can give;
  - that line is no later than 1 s after the change, a threshold for this run at 100 ms and not a promise of the guard;
  - every line reads healthy with no error.
    The probe sees the state once in an interval, so a single failed sample between two of its looks can escape it.

  A view that does not pass is reported as it was seen, and the design keeps or changes its statement by the result;
  nothing in the guard is changed by this plan to make it pass.
  If the guest cannot be run, the step stays open, the plan stays `wip`, and the Outcome says why.
- The documents follow the line-breaking rule, by its checker,
  and cite nothing outside the repository's tracked files.
- An outside review of the plan before the work, and one of the branch after it.

## Outcome

- **Built** as scoped, in the order of the steps:
  - `ErrInvalidConfig`, with the fallback of the README, the guide and the examples returning on it,
    and the owner's choice in the specification's decision log.
  - The compatibility section of the guide, a row for it in the design's decisions made in review,
    the Godoc of the three levels with the hysteresis, and the refused fraction under the option table.
  - The environments the readings were run in and what a bound is compared with, in the guide and the README.
  - `SECURITY.md`, and the steps of a release in `.agents/rules/500-workflow.md`,
    with what each kind of change owes and what v1.0.0 waits for.
  - The job `linux-arm64` of the workflow,
    and the README, the guide, the design and the rule on pull requests in step with it.
  - The part `controller` of `kerneltest/guest/guard.sh`, its run on 6.8,
    and the [report](../research/2026-12-06-memory-controller-enabled-run-again.md):
    both views passed, and the probe printed the new level about 0.2 s after the change.
- **Verified**:
  - The lint and the unit tests with the race detector pass,
    and `go vet` passes for Windows, macOS and FreeBSD.
  - `go doc -short .` gains `ErrInvalidConfig` and nothing else.
  - The tests hold each row of the error's table but one, which is read from the code:
    on a platform without a reader the two functions return `errors.ErrUnsupported`, and no test on Linux reaches that.
  - The benchmarks of the query path allocate nothing, and a sample makes 17 allocations, as before.
  - Every job of the workflow passed on `3a983c8`, `linux-arm64` among them, which was its first run;
    the commits after it change tests, the guest script and documents.
  - The steps of a release were read against the five releases of the verification.
  - Two outside reviews of the plan, and three of the branch, by another model; the last found nothing.
    The first of the plan found that the second view of the controller could not show the rule for a level taken for the real root,
    which left the scope;
    the second, that the Godoc of the levels did not hold through the hysteresis.
    The first of the branch found three things, each corrected:
    the guide said too much of a bound under the usage of its cgroup,
    the tests left rows of the error's table open,
    and the steps of a release asked for the workflow run of a commit they made later.
- **Left to the owner**, and held by the steps of a release for v1.0.0:
  - Private reporting of vulnerabilities is off on the repository, so gap 8 is open until it is enabled:
    `SECURITY.md` points a reporter at it.
  - The compatibility section is the author's, and the specification's decision log has no line for it yet.
  - The first consumer has not run a release under its own load.
- **Differs from the plan**:
  - The plan was rewritten once on its first review, after its first commit; the scope above is the rewritten one.
  - Two research reports where the plan has one.
    The [first](../research/2026-12-06-memory-controller-enabled-under-a-running-guard.md) had the probe's clock starting before `READY`,
    and read the second sample out of a probe that sees no samples.
    The part of the guest script was reworked on the review of the branch and run again, and the second report supersedes the first.
  - The row on what a sample costs, in the steps of a release, asks for the cost runs:
    a first form asked for them only where the benchmarks of a sample rise, which the specification does not allow.
- **Not checked**:
  - The job on arm64 runs the unit tests; no guest of the kernel tests is arm64.
  - The controller was run by root on the node of one guest, not in a container an engine made,
    and a controller taken away again was not run.
