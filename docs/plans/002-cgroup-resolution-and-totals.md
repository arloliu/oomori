# 002 — cgroup resolution, total memory and available memory

- Status: done

## Goal

oomori resolves the cgroup of the process on cgroup v1 and v2, reads every visible level,
and exposes `TotalMemory` and `AvailableMemory` on Linux.

## Scope

In scope:

- Path resolution from `/proc/self/cgroup` and `/proc/self/mountinfo`.
- Reading limit, usage and inactive file pages per level, and `MemTotal` and `MemAvailable` from `/proc/meminfo`.
- The two exported functions, as defined in `docs/design.md`.

Out of scope:

- The sampler and the `Guard`, which are in [003-sampler-and-guard.md](003-sampler-and-guard.md).
- Windows and macOS, which are in [005-windows-macos-host-memory.md](005-windows-macos-host-memory.md).

Depends on [001-real-kernel-harness.md](001-real-kernel-harness.md) for what a container can see.
That part of plan 001 is done and reported under `docs/research/`; the steps still open there do not block this plan.

The rules this plan implements are in `docs/design.md`:
Arithmetic, Headroom, Resolving the cgroup directory, and A limit supplied by the caller.

## Steps

- [x] First, before any resolver code: on both target kernels, in the guests of plan 001,
      on the node and inside a container that is not privileged,
      open a cgroup directory and one of its files and compare the mount ID in `/proc/self/fdinfo` with `mountinfo`.
      The resolver in the design rests on this; if it cannot be read, stop and take the design back to the owner.
      It can be read, and it matches, in all four places ([report](../research/2026-11-26-mount-id-and-kept-descriptors.md)).
- [x] Parsers for `/proc/self/cgroup`, mountinfo, the `fdinfo` of an open file, `memory.stat`, the limit and usage files,
      `cgroup.controllers`, `memory.use_hierarchy` and `/proc/meminfo`.
      Each takes a reader or a directory, bounds what it reads, has a fuzz target,
      and has fixtures named after the kernel they came from.
      The text of `fdinfo` and the whole of `mountinfo` come from the guest runs further down,
      on the node and in a container, on both target kernels.
- [x] Resolution, step by step as the design lists it: which version, the path, the candidates, which levels are visible.
      The mount ID of a directory comes through a seam, so a fixture states which mount each directory is on.
      Fixtures: cgroup v1, cgroup v2, the hybrid layout of Ubuntu 20.04 with and without its cgroup v1 memory mount,
      a container in its own namespace, a container in the host's namespace, a systemd service under slices,
      a mount covered by a cgroup mount and by a `tmpfs`, a mount moved over another,
      a mount placed on the way to the directory and on the directory itself,
      a bind mount over a single file of a level while a second mount shows the level intact,
      a symbolic link under a covering mount that leads back onto the candidate,
      a mount that appears between the check of a directory and the opening of its files,
      a `mountinfo` entry whose ID now belongs to a different mount,
      two candidates of which one shows the leaf and the other its parent,
      a root field that is not a prefix of the path, a root field of `/..` beside a normal mount and as the only mount,
      a process path with `..`, a controller list such as `memory,hugetlb`,
      a path with an escaped space, and no cgroup mount at all.
- [x] Level reading: both "no limit" forms, the cgroup v1 limit as the lesser of two fields at every level,
      and the two expected absences by the exact test the design gives;
      any other missing or unreadable file, and a missing key in `memory.stat`, is an error.
- [x] The arithmetic rules: clamping every subtraction at zero, the kB conversion with its overflow check,
      a reading above 2^60 refused, and `MemAvailable` capped at `MemTotal`.
- [x] `TotalMemory` and `AvailableMemory` on those fixtures, with the cases under Verification.
- [x] The bound from `OOMORI_MEMORY_LIMIT` for both functions, with the units, the format and the errors the design states.
      The size parser has a fuzz target.
- [x] Refuse cgroup v1 with `memory.use_hierarchy` of 0.
- [x] On both target kernels, in the guests of plan 001, with oomori's own resolver:
      that the mount ID of an open directory and of an open file can be read and matches `mountinfo`;
      a cgroup v2 level without the memory controller; a covered mount; a mount moved over another;
      a mount placed on the way to the directory; a bind mount over one file; a symbolic link back onto the candidate;
      and two candidates that each show part of the path.
      These are the rules the design marks unverified.
      `kerneltest/guest/vm.sh resolve` runs them, and every check passed on both kernels.
- [x] Write the research report of those runs
      ([report](../research/2026-11-26-resolver-under-real-mounts.md)).
- [x] Ask the owner whether `memory.high` counts as a limit and whether swap counts as available;
      `docs/design.md` has the recommendations.
      Neither counts; both answers are in the decision log of `docs/spec.md` and under Headroom in `docs/design.md`.
- [x] Add oomori's two functions, and `memlimit`'s own fallback composed with its cgroup reader,
      to the real-kernel `automemlimit` comparison from plan 001
      ([report](../research/2026-11-26-oomori-beside-automemlimit.md)).
- [x] Create `README.md` and `doc.go`, and write the Godoc of the exported functions.

## Verification

- Unit tests on fixture trees pass on any host.
  Every layout above resolves to the expected directory and number of levels, or to the expected error.
- `TotalMemory` returns the expected number for: no cgroup, every level unlimited, a limit above the memory of the machine,
  an ancestor with a lower limit than the leaf, and a host tighter than every cgroup.
- `AvailableMemory` returns the expected number for the same cases, and for:
  a parent with a higher limit but less room than the leaf, where the least room wins;
  page cache excluded from usage; usage above the limit, which gives 0 and no error;
  inactive file pages above usage, which gives a working set of 0.
- cgroup v1 with three visible levels, the leaf unlimited and its parent limited:
  the parent's limit is paired with the parent's usage, not the leaf's.
- Both cgroup v1 "no limit" numbers, for 4 KiB and for 64 KiB pages, and the largest `int64`, are read as no limit on any host.
- A missing file that is not an expected absence gives an error, never a larger number.
  A cgroup v2 mount point whose root field is `/`: with no `cgroup.controllers` it is an error;
  with `cgroup.controllers` and no memory files it is skipped as the real root;
  with memory files it is read as the root of a namespace.
- With a bound and an own level that has no memory files, the usage of the nearest level above it is used.
- `MemAvailable` above `MemTotal` gives a host headroom equal to `MemTotal`; a tighter cgroup level still decides the result.
- A reading just below, at and above 2^60: the first two are used, the third is an error.
  Two large operands with a small difference give that difference, never 0.
- A directory or a file that is not on its candidate's mount is never read from, in each of the mount fixtures.
  With the leaf hidden and its parent readable, the parent's limit and usage are in the result.
  With one file of a level covered and a second mount showing the level intact, the result comes from the second mount,
  in either order of the two candidates.
  With that file covered through every candidate, the result is an error, not a result without the level.
  This holds for each file a level is read through: `cgroup.controllers`, the limit, the usage, `memory.stat`,
  and `memory.use_hierarchy` on cgroup v1.
- `cgroup.controllers` covered by a file that omits `memory`, with a second mount showing the real list and a limit:
  the limit is in the result; covered through every candidate, the result is an error, not a skipped level.
- With the mount ID of the open directory unchanged and the root field or mount point of that ID different in the second read of `mountinfo`,
  the resolution fails.
  It fails too when that ID is absent from the second read, as after a lazy unmount; neither gives the host terms alone.
  It fails when only the filesystem type or the controller option of that entry changed,
  and when a second candidate is intact.
- A cgroup path that itself contains `:` is parsed whole, on cgroup v1 and v2.
- A mount ID that cannot be read or parsed gives an error, never the host terms alone.
  The `fdinfo` parser has fixtures in the form of both target kernels, with a missing, a malformed and an oversized ID, and a fuzz target.
- A process path with a `..` component fails the resolution and reads nothing outside the mount.
  A root field of `/..` on a second mount does not disturb the resolution through the normal one;
  as the only mount it leaves no level visible, with no error.
- `/proc/meminfo` with lines that have no unit and a line larger than 2^60 bytes parses without error,
  and so does a cgroup v1 `memory.stat` with `hierarchical_memsw_limit` at the "no limit" value.
- With no level that gave a reading and a bound set, the usage is `MemTotal − MemAvailable`, and 0 when `MemAvailable` is the larger.
- On the hybrid layout without its cgroup v1 memory mount, no level is visible and the host terms apply; cgroup v2 is not tried.
- `memory.use_hierarchy` of 0 at the leaf, and of 0 at a visible ancestor with 1 at the leaf, each give an error from both functions.
- The owner's answers on `memory.high` and swap are in `docs/design.md`, and the two open questions are closed.
- `README.md` names the blind spot of a limit the process cannot read and shows how to supply the bound.
- With a bound, `TotalMemory` returns the lesser of the bound and the total it reads,
  and `AvailableMemory` returns the least of the raw availability it reads and the bound minus the working set of the own level.
  Cases: a bound below, equal to and above the limit that was read, and a bound below the current usage, which gives 0.
- The variable: unset and empty mean no bound; 2^60 is accepted;
  `0`, a negative number, a word, 2^60 + 1
  and a number too large for `uint64` each give an error from both functions.
  Units: `512Mi`, `512MiB`, `512mib` and `512MIB` give 536870912; `512M`, `512MB` and `512m` give 512000000;
  `1024`, `1024B` and `1Ki` give 1024; `1Ti` gives 2^40.
  `1048576Ti` is 2^60 and is accepted; `1048577Ti`, above 2^60, and `16777216Ti`, which overflows `uint64`, give an error.
  `0B`, `0Mi` and `00` give an error as `0` does.
  A unit alone, a unit not in the table such as `1Pi`, a space before or after, a fraction, a sign,
  trailing characters, and digits that overflow `uint64` before any unit is applied each give an error.
- Every parser has a fuzz target that runs clean, and rejects an oversized input.
- On both target kernels, `TotalMemory` gives the right answer in every scenario of the `automemlimit` comparison
  where the limit can be read.
- The comparison says whether `automemlimit` v1.0.2 with its fallback would have been enough.
- Each unverified rule of the design has a measured answer, and the design is updated to it.

## Outcome

Built: the parsers, the resolver and the level reading in `internal/cgroup`,
and `TotalMemory` and `AvailableMemory` with the bound from `OOMORI_MEMORY_LIMIT` in the root package, on Linux.
`kerneltest/guest/vm.sh` gained `resolve`, which runs the library's own resolver against real mounts,
and `start`, which boots a guest without rebuilding it.

Research files:

- [the resolver under real mounts](../research/2026-11-26-resolver-under-real-mounts.md):
  every check passed on 5.4 and 6.8, and a run with the refusal to follow a link removed fails in the link scenario alone.
- [oomori beside automemlimit](../research/2026-11-26-oomori-beside-automemlimit.md):
  for the total alone, v1.0.2 with its fallback would have been enough in every scenario but a limit above the memory of the machine.

The owner decided that `memory.high` is not a limit and that swap is not available memory.

How it differs from the plan:

- Three rules of the resolver have no measured answer and rest on unit tests:
  the second read of `mountinfo` when a mount is placed during the walk, the pinning of a mount by an open directory,
  and the failure on a mount ID that cannot be read.
  `docs/design.md` labels them unverified and keeps them as an open question that no plan covers yet.
- The mounts of the guest runs were placed by root on the node, not inside a container;
  the container run was a baseline with no mount changed.
- On cgroup v2 `TotalMemory` is too high in the comparison scenarios where only a parent has the lower limit,
  as every `automemlimit` column is; the bound of the caller is the remedy, and the comparison did not set it.
- `AvailableMemory` was checked on real kernels for the absence of an error, not for its value.
- Choices the design did not state were made while implementing and are now in `docs/design.md`:
  the bound on each read, which errors of an open mean a hidden level, and the order of validation.
- The guest scripts were not run through `shellcheck`, which was not installed.
