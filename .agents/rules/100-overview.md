# 100 — Overview & Prime Directives

## Purpose

oomori is a runtime memory guard for Go processes.
A caller asks it whether an allocation of a given size is safe, and may reserve that size before allocating.
The guard is a cheap, early hint that memory is running short,
so that the process sheds on its own and recovers fast after;
it must not make a tight moment worse.
It lowers the chance of an out-of-memory kill;
it does not guarantee that one never happens, because a guarantee would cost too much performance.

## Requirements and design

- [`docs/spec.md`](../../docs/spec.md) is the only statement of the requirements:
  target environments, requirements, non-goals, starting parameters and the owner's decisions.
- [`docs/design.md`](../../docs/design.md) is the current design, including the API sketch and the known blind spots.

Read both before any design or API work.
`450-docs-and-plans.md` says how these documents, the plans and the research files are kept.

## Toolchain

- The module's minimum Go version is the `go` directive in `go.mod`.
  `mise.toml` pins the development toolchain (Go and golangci-lint); keep them separate.
- Runtime dependencies are intentionally minimal — check `go.mod` before adding any.
  Prefer the standard library.
  The one agreed exception is `shirou/gopsutil`, imported only in files built for macOS.
- `.golangci.yaml` blocks: `github.com/golang/protobuf`, `github.com/satori/go.uuid`, `github.com/gofrs/uuid`.

## Prime Directives

1. Small diffs.
   Don't rewrite files unnecessarily.
2. No sensitive data in the repository or in commit messages:
   no company, site, host or person names, no local paths.
3. Never describe the guard as preventing out-of-memory kills.
   It lowers their probability, and documentation says so.
4. The query fast path does no file read, no system call and no garbage collection (`600-perf-sec.md`).
5. The room left is computed at every visible level of the cgroup hierarchy, never at the leaf alone;
   the level with the least room decides the answer.
