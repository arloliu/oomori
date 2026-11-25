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

- [ ] A host reader interface that the Linux, Windows and macOS code implement and the guard consumes.
- [ ] Windows: the read part behind a build tag, kept as thin as the reference libraries' code;
      the decode part without a build tag.
- [ ] macOS: the read part calls gopsutil; add the requirement to `go.mod`
      and record the exception in `.agents/rules/100-overview.md`.
- [ ] Other platforms: return `errors.ErrUnsupported`; the guard admits every request and marks it in `Stats`.
- [ ] Fixture tests of the decoding, including the size and field offsets of the Windows struct, overflow, and pages times page size.
      The fixtures are written from the documented struct layout, not captured from a machine; say so next to them.
- [ ] Guard tests with a fake host reader.
- [ ] State the unexecuted read part as a known risk in `README.md`.

## Verification

- `go build ./...` and `go vet ./...` pass for Windows and macOS with `CGO_ENABLED=0`.
- The fixture tests and the fake-reader tests pass on Linux.
- A Linux binary built from the module contains no gopsutil (`go version -m`).
- Nothing is verified by execution on Windows or macOS, and the documentation says so.

## Outcome

Filled in when the plan is done.
