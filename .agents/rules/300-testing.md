# 300 — Testing

## Organization

- **Unit**: `*_test.go` beside the code (same package or `_test` suffix).
- **Benchmarks**: `*_bench_test.go`.
- **Fuzz**: `Fuzz*` targets, usually in `fuzz_test.go`, for every parser of a kernel file.
- **Real-kernel**: tests that need an actual cgroup v1 or v2 hierarchy run in a virtual machine or a container.
  They are not part of `make test`, and no make target runs them yet; add one with the first such test.
  They live under `kerneltest/`, which `./...` does not reach:
  `kerneltest/guest/` holds the scripts that boot a guest and run the scenarios in it,
  and each program under `kerneltest/probe/` is a module of its own.
  `kerneltest/guest/vm.sh` is the entry point; its header lists what it can do.

## Rules

- No emojis in test output.
- `t.Context()` for contexts, `t.Setenv()` for env.
- `for b.Loop()` for benchmarks.
- Assertions: `testify` (`require`, `assert`).
- Cleanup via `t.Cleanup` or `defer`.
- `t.Parallel()` where safe; `tparallel` flags misuse.
- Parsers of `/proc` and cgroup files take a reader or a directory, never a fixed path,
  so a unit test feeds them fixture text or a tree under `t.TempDir()`.
- Fixture text comes from a real kernel.
  Name the kernel version next to the fixture, because the formats differ between versions.
- A unit test must pass on any host: it never depends on the cgroup version or the limits of the machine that runs it.

## Async

Sleep-based waits are timing-dependent and flake under `-race`.

- Never use `time.Sleep` to wait for state.
  Wait on an event or a signal instead.
- When polling is the only option, use `require.Eventually` with a bounded timeout.
- `time.Sleep` is acceptable only to *inject* a delay into the scenario itself.

## Patterns

Table-driven only when there are multiple cases:

```go
tests := []struct{ name string; in X; want Y }{...}
for _, tt := range tests {
    t.Run(tt.name, func(t *testing.T) { ... })
}
```

Single case: plain function.

## Running

```bash
make test    # all packages, -short, -race
make bench   # every benchmark
```

`make` with no target prints the help list.
