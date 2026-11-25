# 600 — Performance & Security

## The query fast path

`Available`, `CanAllocate` and `TryReserve` are called at high frequency, often once per message a caller handles.
They read the latest snapshot and nothing else.

On that path:

- No file read and no system call.
  The background sampler is the only code that reads `/proc` and the cgroup files.
- No heap allocation in `Available` and `CanAllocate`.
- No lock: an atomic snapshot, and compare-and-swap for reservations.
- No garbage collection is triggered, neither `runtime.GC` nor `debug.FreeOSMemory`.

A large allocation may re-read the cgroup status before it answers; that is a slow path, taken on purpose.

Claims about speed need numbers.
Benchmarks live in `*_bench_test.go`;
run them before and after a change to the fast path, and report allocations with `-benchmem`.

## The sampler

- Background goroutines are scoped to a context — no unbounded goroutines.
- A failed read never panics.

## Parsing kernel files

The contents of `/proc` and the cgroup files change between kernel versions and container runtimes.
Treat them as input that may be malformed.

- Return a wrapped error on input the parser does not understand.
  Do not panic.
- Bound what is read from each file.
- "No limit" is a value, not an absence:
  cgroup v2 writes `max`, and cgroup v1 writes a number near the top of the `int64` range that depends on the page size.
  Recognise both before doing arithmetic.
- Guard arithmetic on limits and usage against overflow and against usage above the limit.
- `gosec` is enabled; suppress only with a specific `//nolint:gosec // reason`.
