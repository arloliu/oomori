# 600 — Performance & Security

## The query fast path

`Available`, `CanAllocate` and `TryReserve` are called at high frequency, often once per message a caller handles.
They load atomic values and nothing else.

On that path:

- No file read and no system call.
  The background sampler is the only code that reads `/proc` and the cgroup files.
- No heap allocation, in `TryReserve` and `Release` as well: a reservation is a value.
- No lock: atomic loads, and one compare-and-swap for a reservation.
- No clock read; a watchdog outside the path keeps the state the path loads.
- No garbage collection is triggered, neither `runtime.GC` nor `debug.FreeOSMemory`.

One slow path exists, taken on purpose:
`TryReserve` and `Reserve` ask the sampler for a fresh sample and wait for it
when the size is at or above the threshold for a large reservation.
`Available` and `CanAllocate` never do.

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
  Recognise both before doing arithmetic, by the rule in `docs/design.md`, never by comparing with one literal.
- A missing or unreadable file is an error unless `docs/design.md` names it as an expected absence.
  It is never taken as "no limit".
- Guard arithmetic on limits and usage against overflow, and clamp every subtraction of readings at zero.
- `gosec` is enabled; suppress only with a specific `//nolint:gosec // reason`.
