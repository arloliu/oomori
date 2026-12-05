# Host memory on Windows and macOS, and a macOS-only dependency

- Date: 2026-11-25
- Kind: source reading of two libraries, plus a build experiment
- Libraries: `github.com/shirou/gopsutil/v4` v4.26.6 (its `mem` package) and `github.com/pbnjay/memory`
- Build experiment: Go 1.26.8 on Linux, cross-compiling

Superseded in part: macOS no longer reads its memory through gopsutil but through `sysctl` with the standard library,
and what a consumer's own `go.mod` gains was tried,
in [2026-12-05-macos-memory-from-sysctl.md](2026-12-05-macos-memory-from-sysctl.md).

## Questions

1. How do mature Go libraries read total and available memory on Windows and macOS without cgo?
2. If oomori imports gopsutil only in files built for macOS, what does a Linux build still pay?

## Read from source

| | Total | Available |
|---|---|---|
| Windows, both libraries | `ullTotalPhys` from `GlobalMemoryStatusEx` in `kernel32.dll` | `ullAvailPhys` from the same call |
| macOS, gopsutil | sysctl `hw.memsize` | free plus inactive pages from `host_statistics(HOST_VM_INFO)`, times the page size; the call goes through `ebitengine/purego`, not cgo |
| macOS, `pbnjay/memory` | sysctl `hw.memsize` | runs the `vm_stat` program and parses its output |

- The Windows call needs only the standard library.
- Running `vm_stat` starts a process, which does not suit a sampler that runs every 100–250 ms.
- `host_statistics` is a Mach call that the Go standard library does not wrap, which is why gopsutil depends on `purego`.
- On Windows, gopsutil's `mem` package imports `yusufpapurcu/wmi` and `go-ole/go-ole`.

## Measured: importing gopsutil only for macOS

A throwaway module had one file built only for macOS that calls `mem.VirtualMemory()`,
and an empty implementation for every other platform.

| Check | Result |
|---|---|
| build with `CGO_ENABLED=0` for linux/amd64, darwin/amd64, darwin/arm64, windows/amd64 | all succeed |
| `go vet` for macOS | clean |
| modules in the Linux and Windows binaries (`go version -m`) | none |
| modules in the macOS binary | gopsutil, `ebitengine/purego`, `golang.org/x/sys` |
| Linux build with an empty module cache | downloads nothing |
| `go.mod` after `go mod tidy` | one direct requirement, gopsutil, and eight indirect ones: `ebitengine/purego`, `golang.org/x/sys`, `go-ole/go-ole`, `yusufpapurcu/wmi`, `tklauser/go-sysconf`, `tklauser/numcpus`, `lufia/plan9stats`, `power-devops/perfstat` |
| `go.sum` | 32 lines |
| minimum Go version of gopsutil | 1.24 |

## Conclusion

- macOS: use gopsutil's `mem.VirtualMemory()`, imported only in files built for macOS.
  A Linux build neither compiles nor downloads it.
  The requirement lines in `go.mod` and `go.sum` are visible on every platform,
  and `go mod tidy` and `go mod vendor` fetch the modules.
- Windows: call `GlobalMemoryStatusEx` directly through the standard library.
  Using gopsutil there would bring in two COM libraries for one call.

## Limits

- Neither the macOS nor the Windows binary was run.
- What a consumer's own `go.mod` gains as indirect requirements was not tried.
