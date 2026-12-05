# 021 — The layout of the root package

- Status: wip

## Goal

Before the first release, leave in the root package the guard and its public API only,
in files named for what they hold, and move what does not touch the guard's state into `internal/`.
No behaviour and no exported name changes.

The root holds 43 Go files in one package: 19 of tests, 6 of under 25 lines that only choose a platform,
and 18 of source.
Three things make it hard to keep:
the calls that return memory are spread over `queue.go` and `sampler.go`,
while their tests are `free_test.go` and `free_gap_test.go`;
"host" names both the memory of the machine and the platforms without cgroups, over nine files with build tags;
and the readers of the system sit beside the guard's state machine with nothing but habit between them.

The owner chose the scope on 2026-12-05, and asked for a second plan from another model;
this plan is the two put together.

## Scope

In scope:

- **`free.go`**: the guard's own calls to return memory, moved as they are.
  From `queue.go`: `watchHead`, `watchRoom`, `watchShort`, `netWait`, `askFree`, `startFree`, `gap`
  and the constants `maxFreeGap`, `maxNetGap`, `netAge` and `callGapFactor`.
  From `sampler.go`: `freeLoop`, `freeOnce` and `readFreeRuntime`.
  `reclaim.go` keeps `Reclaim` and the gap of its own.
- **`internal/bytesize`**: the parser of a size, `Parse`, with its tests and its fuzz target.
  `envLimit` and `envBound` stay in the root, in `options.go`.
- **`internal/cgroup`** gains the reader of the levels of a running process, today `levels_linux.go`:
  the interface `LevelReader`, `ErrLostLevel`, and a constructor that returns the interface,
  so that a platform without cgroups gets a nil interface and not a nil pointer inside one.
  Nothing it exports today changes.
- **`internal/hostmem`**: the memory of the machine on each system.
  The parser of `/proc/meminfo`, the struct of Windows and the decoding of macOS's `sysctl`, with no build tag,
  and one file for each system that reads it: `read_linux.go`, `read_windows.go`, `read_darwin.go` and `read_other.go`.
  Its fixtures of `/proc/meminfo` move with it.
- **The root without build tags** in its source:
  one `platform()` in `seams.go` and one `TotalMemory` and `AvailableMemory` in `memory.go`.
  On a platform without support both functions return `errors.ErrUnsupported`
  before the environment variable is read, as today.
- **The workflow**: `go vet` for FreeBSD beside Windows and macOS, and the macOS job's test at its new path.

Out of scope:

- The guard's struct and its state machine:
  `guard.go`, `sampler.go`, `queue.go`, `free.go`, `reclaim.go`, `level.go` and `stats.go` share one mutex,
  and plans 003 to 019 measured their behaviour.
- `budget.go`, `runtime.go` and `terms`:
  moving them would export about 25 names and fields that seven test files set directly.
- `kerneltest/`: 45 documents cite its paths, and a research file is not edited.
- A package of helpers for `WithText`, `MaxBytes`, `Sub` and `CheckBytes` of `internal/cgroup`.

## Steps

- [x] `free.go`.
- [x] `internal/bytesize`.
- [x] The reader of the levels into `internal/cgroup`.
- [x] `internal/hostmem`, and the root without build tags.
- [x] The workflow, and the design where it names a file or a package.

## Verification

- `go doc -short .` is the same before and after.
- The unit tests with the race detector and the lint, after each step.
- `go vet`, and the tests compiled with `go test -c`, for Linux, Windows and macOS on both processors and for FreeBSD.
- The probe modules under `kerneltest/probe/` build.
- The benchmarks of the query path allocate nothing, as before, and a sample allocates no more than before.
- The fuzz targets that moved find their seeds: a run of 5 s each.
- The jobs of the workflow pass, the one on macOS with the reader's test at its new path.
- No run in a guest is owed: nothing the guard does changes.

## Outcome
