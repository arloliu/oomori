# 005 — Host memory on Windows and macOS

- Status: done

## Goal

`TotalMemory`, `AvailableMemory` and the guard work on Windows and macOS with a host layer and a Go runtime layer,
and every other platform compiles and returns `errors.ErrUnsupported`.

## Scope

In scope:

- Windows: `GlobalMemoryStatusEx` through the standard library.
- macOS: gopsutil's `mem.VirtualMemory`, imported only in files built for macOS.
- The fallback for other platforms.

Out of scope:

- Container or job limits on these platforms.
- Running anything on Windows or macOS; the development environment cannot.

Depends on [003-sampler-and-guard.md](003-sampler-and-guard.md).
Background is in [../research/2026-11-25-gopsutil-darwin-only.md](../research/2026-11-25-gopsutil-darwin-only.md).

## Steps

- [x] Host readers for Windows and macOS behind the seam that plan 003 defines; the guard and its unsupported mode already exist.
- [x] Windows: the read part behind a build tag, kept as thin as the reference libraries' code;
      the decode part without a build tag.
- [x] macOS: the read part calls gopsutil; add the requirement to `go.mod`.
      The exception is already recorded in `.agents/rules/100-overview.md`.
- [x] Other platforms: the two functions return `errors.ErrUnsupported`, and the build selects the unsupported mode of the guard.
- [x] The caller's bound on Windows and macOS, with the host's used memory as its usage.
- [x] Fixture tests of the decoding, including the size and field offsets of the Windows struct, and overflow.
      The struct is built by an untagged helper that sets its length field, and a test asserts the length is 64.
      The fixtures are written from the documented struct layout, not captured from a machine; say so next to them.
- [x] Guard tests with a fake host reader.
- [x] State the unexecuted read part as a known risk in `README.md`.

## Verification

- `go build ./...` and `go vet ./...` pass with `CGO_ENABLED=0` for
  `linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/arm64`, `darwin/amd64`,
  and `freebsd/amd64` as the platform without support.
- The unsupported mode, through a fake reader on Linux: `New` succeeds, every request is admitted,
  and the statistics say so; `TotalMemory` and `AvailableMemory` return `errors.ErrUnsupported`.
- With a bound and a fake host reader, the total and the available amount follow the design's equations.
- The fixture tests and the fake-reader tests pass on Linux.
- A Linux binary built from the module contains no gopsutil (`go version -m`).
- Nothing is verified by execution on Windows or macOS, and the documentation says so.

## Outcome

Built: a host reader for Windows, `GlobalMemoryStatusEx` through the standard library,
and one for macOS, gopsutil's `mem.VirtualMemory`, imported only in files built for macOS.
On both, `TotalMemory`, `AvailableMemory` and the guard use the memory of the machine and the caller's bound,
with no cgroup layer; every other platform keeps `errors.ErrUnsupported` and the unsupported mode of the guard.
The struct of Windows, its decoding and the checks of both readers are untagged and tested on Linux:
its size of 64 bytes and its field offsets, a fixture written from the documented layout, and amounts above 2^60.
A guard with a fake host reader and no cgroup layer follows the design's equations.

The verification passed: build and `go vet` for the six targets, lint for Linux, Windows and macOS,
and no gopsutil in a Linux binary (`go version -m`).
Nothing was run on Windows or macOS; `README.md`, `doc.go` and `docs/design.md` say so.

How it differs from the plan:

- `go mod tidy` in a module that requires oomori adds gopsutil and eight of its modules as indirect requirements,
  which the research had left open; its Linux build needs none of them.
  The two probe modules that require oomori were tidied, and the README says so for consumers.
- No new research file: the background is in [../research/2026-11-25-gopsutil-darwin-only.md](../research/2026-11-25-gopsutil-darwin-only.md).
