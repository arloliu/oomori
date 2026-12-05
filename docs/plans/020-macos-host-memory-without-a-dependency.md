# 020 — Host memory on macOS without a dependency

- Status: done

## Goal

Read the memory of the machine on macOS with the standard library alone, and drop gopsutil,
if a probe on a macOS runner shows that the kernel's `sysctl` values are enough.

gopsutil is compiled and downloaded for macOS only,
but a module that requires oomori lists it and eight of its modules as indirect requirements on every platform:
measured on a module with one import of oomori, 9 indirect requirements and 32 lines of `go.sum`.
Go has no requirement that holds for one system only, and `go mod tidy` reads every build tag as set.

The owner chose on 2026-12-05 to probe a macOS runner first,
and with that to run this code on macOS, which the [specification](../spec.md) left out until now.

## Scope

In scope:

- **The probe**: one job of the workflow on a macOS runner that prints what the kernel offers,
  beside `vm_stat` and what gopsutil returns in the same run.
  - Whether these names exist and what they hold:
    `hw.memsize`, `vm.pagesize`, `vm.page_free_count`, `vm.page_speculative_count`,
    `vm.page_purgeable_count`, `vm.page_pageable_external_count` and `vm.page_pageable_internal_count`.
    Their names were read from a summary of the kernel's source and not from the source itself.
  - Whether the count of file-backed pages holds the speculative ones:
    the active, inactive and speculative pages of `vm_stat` against its file-backed and anonymous pages.
  - How far a sum of these is from what gopsutil calls available, the free, speculative and inactive pages
    (read in the kernel's `host.c`: its count of free pages holds the speculative ones).
    No name was found that gives the inactive pages, so the two cannot be equal.
- **The reader**, if the probe passes: total from `hw.memsize`,
  available from the free, file-backed and purgeable pages times the page size,
  through `syscall.Sysctl` and `syscall.SysctlUint32`.
  The decoding of the raw values has no build tag and is tested on Linux.
- **A job on macOS** that runs the tests there,
  with one that calls the reader and checks it against `sysctl` and `vm_stat`.
- **The documents**: the decision log of the specification, the design, the README and the Godoc;
  a research file for the probe.

Out of scope:

- cgo, by requirement 9 of the specification.
- Running anything on Windows.
- An Intel runner: the code is the same for both processors.
- The layout of the files, which is a plan of its own.

If a name is missing or the sum is of no use, this plan stops and the owner chooses again:
a module of its own for the macOS reader that a consumer imports, which was tried on two throwaway modules
and leaves a consumer that does not import it with no requirement, or gopsutil as it is.

## Steps

- [x] The probe job, and its output read.
- [x] The reader and its tests, and gopsutil out of `go.mod`.
- [x] The job on macOS that runs the tests.
- [x] The documents and the research file.

## Verification

- The probe: every name above exists on the runner and holds a number;
  `hw.memsize` is what gopsutil returns as the total.
- The reader on the runner: the total equals `sysctl -n hw.memsize`,
  the available is above 0 and at most the total,
  and it is within a tenth of the total of the sum of the same counts read from `vm_stat` in the same test.
  The distance from gopsutil's available is reported and not judged.
- A module with one import of oomori has no indirect requirement after `go mod tidy`.
- The unit tests with the race detector and the lint on Linux;
  `go vet` for Windows and macOS on both processors.

## Outcome

- **Probed** on hosted runners of macOS 26.7.2 on arm64 ([report](../research/2026-12-05-macos-memory-from-sysctl.md)).
  Every name exists, and `hw.memsize` is what gopsutil returned as the total.
  The file-backed pages hold the speculative ones.
  No name gives the inactive or the active pages.
- **Built**: the reader as scoped, and gopsutil out of `go.mod`.
  A module with one import of oomori lists no indirect requirement, where it listed 9,
  and 8 lines of `go.sum`, where it had 32.
- **Run**: the job on macOS runs the unit tests with the race detector, and they pass.
  The reader returned the total that `sysctl` prints, and an available amount 254 pages from the same counts of `vm_stat`.
  It was 10% and 11.5% of the total above the free, speculative and inactive pages that gopsutil counts.
- **Differs from the plan**: every value is read with `syscall.Sysctl` and none with `syscall.SysctlUint32`,
  which fails on the count of purgeable pages, wider than 32 bits there.
  `go vet` also runs for FreeBSD, by hand and not in the workflow.
- The decision is in the specification's log, and the design, the README and the Godoc describe the reader.
