# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.0.0] - 2026-12-07

The API is stable from this release:
the [user guide](docs/guide.md#compatibility) says what a release keeps until a new major version,
and what a minor release can add or change.
No rule of the guard changed since 0.1.0: what it admits, when it samples and when it returns memory are the same.

### Added

- **`ErrInvalidConfig` tells a wrong setting from a machine that cannot be read.**
  `New`, `TotalMemory` and `AvailableMemory` return it for an invalid option
  and for a value of `OOMORI_MEMORY_LIMIT` that is not a size.
  A program that falls back to `Unlimited` when `New` fails can stop on it,
  so that a mistyped value does not turn the guard off.

### Changed

- **A sample costs less.**
  It reads its files by the bare descriptor, with 45 system calls for three cgroup levels where it made 63,
  and allocates about 0.5 KiB where it allocated 2 KiB.
  `Level` is no longer slowed by reservations made on other processors.
  The change was run on Linux 5.4 and 6.8 before the release
  ([measured](docs/research/2026-12-07-runs-owed-before-v1.md)).
- **The guide says what the runs before this release showed of processes held at the margin:**
  with 10 processes in one container, one of them can go on collecting more often than once in 30 seconds.
  The rule is that of 0.1.0.
- **Linux on arm64 runs at every change.**
  A job of the workflow runs the unit tests there with the race detector;
  the runs on the target kernels stay on amd64.
- **A memory controller enabled while the guard runs was run on a real kernel**, Linux 6.8:
  the guard read the new level and its limit about 0.2 s after the change, at an interval of 100 ms,
  from the host's mount and from inside a cgroup namespace.
  It was tested on fixture trees only.
- **The documents say more of what to expect:**
  what a release keeps from v1.0.0 on, which environments the readings were run in,
  what a bound is compared with outside a container, and how to report a vulnerability.
- **The Windows reader runs at every change.**
  A job of the workflow runs the tests on Windows, amd64,
  and compares `GlobalMemoryStatusEx` with what the system's management interface reports.

## [0.1.0] - 2026-12-06

The first release: a runtime memory guard for Go processes.
A process asks it, cheaply and often, whether an allocation fits, and reads a pressure level,
so that it sheds on its own before the kernel's out-of-memory killer acts.
The guard is a hint, not a defence: it lowers the chance of a kill and does not rule one out.

### Added

- **`New` creates a `*Guard`, and `Unlimited` returns one that admits every request.**
  A background goroutine samples the cgroup levels, the memory of the machine and the Go runtime, every 100 ms by default,
  and every query answers from the last sample.
  A process creates one guard, shares it, and closes it with `Close`.
  `Guard` is a struct: a test that needs another guard in its place declares an interface of the methods it calls.
- **`CanAllocate`, `Available`, `Level` and `TryReserve` work on atomic values and nothing else:**
  no file read, no system call, no lock and no allocation.
- **Reservations.**
  `TryReserve` takes a size out of the available amount at once and returns a `Reservation`;
  `Release` hands it back, on a sample that began after the release.
  `Reserve` waits for room until its context is done, in line behind the calls before it.
- **A pressure level.**
  `Level` reads `LevelNormal`, `LevelLow` or `LevelCritical` from the budget of the last sample.
  `WithLowLevel` and `WithLevelHysteresis` set its two fractions.
- **`Reclaim` asks for a collection after shedding.**
  It returns memory to the system, waits for a sample taken after the collection,
  and reports the room, whether it collected and when to ask again, as a `Reclaimed`.
- **The guard returns free memory to the system by itself,** through `debug.FreeOSMemory`,
  at a gap that grows while memory stays short.
  `WithMaxFreeGap` lowers the ceiling of that growth, and `WithoutFreeOSMemory` turns the guard's own calls off.
- **`TotalMemory` and `AvailableMemory`** return the most the process can use and how much is left, without a guard.
  `TotalMemory` has the signature of a limit provider of `automemlimit`.
- **cgroup v1 and v2, over the whole hierarchy.**
  Every level the process can see is read, and the level with the least room decides.
  Page cache that can be dropped does not count as used.
  A limit lowered, a process moved and a memory controller enabled while the guard runs are followed.
  cgroup v1 with `memory.use_hierarchy` of 0 is refused with an error.
- **An upper bound for a limit the process cannot see.**
  The environment variable `OOMORI_MEMORY_LIMIT`, and the options `WithMemoryLimit` and `WithMemoryLimitString`,
  take a size such as `536870912`, `512Mi` or `512M`; the least bound applies.
- **States and statistics.**
  `Stats` returns a `MemoryStats`: the `State`, the level, the readings of each cgroup level as `CgroupStats`,
  the tightest term, the budget, what is held, and the collections the guard made.
  `TightestHost`, `TightestBound` and `TightestGoRuntime` name the terms that are not a cgroup.
  A guard whose samples fail for the stale age rejects with `ErrStale`, or admits under `StaleAdmit`;
  `WithStaleAge` and `WithStalePolicy` set the two.
- **The errors of a request:** `ErrInsufficientMemory`, `ErrInvalidSize`, `ErrStale` and `ErrClosed`.
- **`WithInterval`, `WithSafetyMargin` and `WithLargeThreshold`** set the sampling interval,
  the part of the total that is never admitted, and the size from which `Reserve` first waits for a fresh sample.
- **Platforms.**
  Linux reads the machine and the cgroup levels.
  macOS reads the machine through `sysctl`, and Windows through `GlobalMemoryStatusEx`;
  the Windows reader has never been run.
  On any other platform the two functions return `errors.ErrUnsupported` and a guard admits every request.
- **Documents:** the [README](README.md), a [user guide](docs/guide.md),
  the [specification](docs/spec.md), the [design](docs/design.md)
  and the reports of each measurement under [docs/research/](docs/research/).

### Requirements

- Go 1.25 or later.
- The standard library alone; only the tests use testify.

### Known limits

- Two processes in one cgroup that each set `GOMEMLIMIT` to 90% of the limit were killed in a part of the measured runs:
  about a quarter where they only ask with `CanAllocate`, and 14 of 80 on Linux 5.4 where they reserve.
  Shares of 40% each with a margin of 5% were never killed;
  the [guide](docs/guide.md#several-processes-in-one-container) says how to size them.
- On cgroup v2 a limit above the container is not visible from inside it; supply it in `OOMORI_MEMORY_LIMIT`.
- A memory controller enabled while the guard runs is tested on fixture trees, and not on a real kernel.
- macOS is run on arm64, on one version of the system.

[Unreleased]: https://github.com/arloliu/oomori/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/arloliu/oomori/compare/v0.1.0...v1.0.0
[0.1.0]: https://github.com/arloliu/oomori/releases/tag/v0.1.0
