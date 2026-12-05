# The memory of a machine that runs macOS, from `sysctl` alone

- Date: 2026-12-05
- Kind: a probe and a test run on hosted macOS runners, plus a build experiment
- System: hosted runners of the image `macos-26-arm64` 20261130.0538, virtual machines of 7 GiB and of 14 GiB;
  the two probe runs printed macOS 26.7.2, Darwin 25.6.0, kernel `xnu-12377.161.15` on arm64,
  and the run of the reader did not print its version
- Revisions: the probe job at `722f498` and `7c38c67`, workflow runs 47523524230 and 47523751219;
  the reader at `f3bb664`, run 47524087381
- Go 1.26.8; `github.com/shirou/gopsutil/v4` v4.26.6 for comparison
- Plan: [020](../plans/020-macos-host-memory-without-a-dependency.md)
- Supersedes in part: [2026-11-25-gopsutil-darwin-only.md](2026-11-25-gopsutil-darwin-only.md),
  whose conclusion for macOS was to use gopsutil

## Questions

1. Does the kernel give, by name, what a reader of total and available memory needs,
   so that the standard library is enough?
2. How far is an available amount built from those values from the one gopsutil returns?
3. What does a module that requires oomori list once gopsutil is gone?

## Method

A job of the workflow on a macOS runner printed the values with the `sysctl` program,
then built a small program that read them through `syscall.Sysctl` and `syscall.SysctlUint32`
and called gopsutil's `mem.VirtualMemory` in the same process, and ran it three times a second apart,
each time followed by `vm_stat`.
A second job ran the unit tests on a runner, with one test that calls the reader
and compares it with `sysctl -n hw.memsize` and with the counts `vm_stat` prints.

## Result

### The names

| Name | On the runner |
|---|---|
| `hw.memsize` | 7516192768 on one runner and 15032385536 on another; the second is what gopsutil returned as the total |
| `vm.pagesize` | 16384 |
| `vm.page_free_count`, `vm.page_speculative_count` | present, 32 bits |
| `vm.page_pageable_external_count`, `vm.page_pageable_internal_count` | present, 32 bits |
| `vm.page_purgeable_count` | present; the `sysctl` program prints it, and `syscall.SysctlUint32` fails on it with "cannot allocate memory" in all three reads, so it is wider than 32 bits; its width was not read |
| `vm.page_inactive_count`, `vm.page_active_count` | unknown; among the names that begin with `vm.page` or `vm.vm_page`, none found that counts the inactive or the active pages |

`syscall.Sysctl("hw.memsize")` returned 7 bytes: the function drops a last byte of 0 as the end of a string.
Filled up to 8 bytes with 0 and read with the least significant byte first, they are the size.
The same decoding reads a value of any width up to 64 bits, so the reader uses it for every value.

### What the counts hold

`vm_stat` prints the active, inactive and speculative pages, and the file-backed and anonymous ones.
In each of its three reads the first three together were exactly the last two together:
837442, 842810 and 846454 pages.
The file-backed pages therefore hold the speculative ones, and the two are not added.

The counts read by name were those of `vm_stat` read a moment later:
in the first read 16954 free pages against 17180, 186237 speculative against 186240,
524368 file-backed against 524377 and 312969 anonymous against 313065.

### Against gopsutil

gopsutil's available amount is the free, speculative and inactive pages
(read in its source and in the kernel's `host.c`, whose count of free pages holds the speculative ones).
The sum tried here is the free, file-backed and purgeable pages.

| Read | Free, file-backed and purgeable | gopsutil | Difference | Of the total |
|---|---|---|---|---|
| 1 | 8946188288 | 7401357312 | 1544830976 | 10.3% |
| 2 | 8865267712 | 7313522688 | 1551745024 | 10.3% |
| 3 | 8813461504 | 7258275840 | 1555185664 | 10.3% |

The machine of these reads had 15032385536 bytes; the purgeable pages are those `vm_stat` printed.
The sum counts every file-backed page, active or not, and the purgeable ones,
where gopsutil counts every inactive page, file-backed or anonymous.
How the file-backed pages divide into active and inactive was not read.

### The reader, run

On a runner of 7516192768 bytes the reader returned that total, which `sysctl -n hw.memsize` printed too,
and 4379787264 bytes available.
The same three counts from `vm_stat` in the same test came to 4375625728 bytes, 254 pages less.
The free, speculative and inactive pages came to 3513581568 bytes: the reader was 11.5% of the total above them.
The whole of the unit tests passed on the runner with the race detector.

### What a consumer lists

A module with one import of oomori, after `go mod tidy`:

| | Indirect requirements | Lines of `go.sum` |
|---|---|---|
| with gopsutil | 9: gopsutil and the eight modules named in the earlier file | 32 |
| without | 0 | 8, for testify and three modules it requires |

`go vet` passes for Windows and macOS on both processors and for FreeBSD.

## Conclusion

- The standard library is enough, with each value read through `syscall.Sysctl`.
  The total is `hw.memsize`.
  The available amount is `vm.page_free_count`, `vm.page_pageable_external_count` and `vm.page_purgeable_count`,
  times `vm.pagesize`.
- The available amount is not gopsutil's: no name was found for the count of inactive pages.
  On the two machines it was 10% and 11.5% of the total above gopsutil's.
- A module that requires oomori lists no module for it.

## Limits

- One version of macOS, on arm64, on virtual machines with nothing stored in the compressor.
  An Intel machine was not run, nor a machine short of memory.
- The names were found by running `sysctl`, not read in the kernel's source.
  A later kernel can change a name or a width; the reader then fails and the job on macOS shows it.
- What a read costs was not measured: five values by name for each sample.
- Which of the two sums is nearer to what a process can allocate without the machine swapping was not measured.
