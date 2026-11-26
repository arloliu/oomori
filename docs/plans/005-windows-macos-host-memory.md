# 005 — Host memory on Windows and macOS

- Status: todo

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

- [ ] Host readers for Windows and macOS behind the seam that plan 003 defines; the guard and its unsupported mode already exist.
- [ ] Windows: the read part behind a build tag, kept as thin as the reference libraries' code;
      the decode part without a build tag.
- [ ] macOS: the read part calls gopsutil; add the requirement to `go.mod`.
      The exception is already recorded in `.agents/rules/100-overview.md`.
- [ ] Other platforms: the two functions return `errors.ErrUnsupported`, and the build selects the unsupported mode of the guard.
- [ ] The caller's bound on Windows and macOS, with the host's used memory as its usage.
- [ ] Fixture tests of the decoding, including the size and field offsets of the Windows struct, and overflow.
      The struct is built by an untagged helper that sets its length field, and a test asserts the length is 64.
      The fixtures are written from the documented struct layout, not captured from a machine; say so next to them.
- [ ] Guard tests with a fake host reader.
- [ ] State the unexecuted read part as a known risk in `README.md`.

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

Filled in when the plan is done.
