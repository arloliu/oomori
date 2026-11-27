# How should the guard admit, release and make `Reserve` wait?

- Date: 2026-11-27
- Kind: design study by reading, with measurements on one development machine
- Machine: Linux 6.17, 32 hardware threads, Go 1.26
- Code: the guard as first built, before the line for `Reserve`

## Question

The first guard keeps the available amount in one atomic number:
`TryReserve` is a compare-and-swap on it, `Release` adds to a second number,
and a published sample adds back what was released.
`Reserve` waited on a channel that each published sample closed, and then tried again, with no order.
Two of the starting gates of plan 003 were not met:
a large `Reserve` starved behind small ones, and 64 goroutines completed fewer reservations in total than one.
Is there a better design, and what is the least change that meets the fairness gate?

## Method

Two outside models, Codex and Gemini, each read the design, the code and the measurements below,
and were asked for at least four different designs, each checked against six invariants:
no admission above the room of the budget in force;
released room back only through a published sample that began after the release;
one consistent `Available` that `CanAllocate` agrees with; a fast path without lock, system call, allocation or clock;
the state checked before admission; and a `Reservation` that is a plain value.
Neither model ran code; their costs are estimates.
The author checked every flaw they named against the code.

Measurements, by the benchmarks and tests of the repository:

- `TryReserve` with `Release`, a fixed number of operations spread over exactly k goroutines:
  the time per operation of the total was
  7.5 ns at k = 1, 19 ns at 4, 27 to 30 ns at 16, 40 ns at 64.
  Padding the two atomic numbers onto separate cache lines did not change it.
- `TestReserveFairness`: a budget of 10000, 2000 goroutines that each `Reserve` 10 bytes and release them at once,
  and one `Reserve` of 1000;
  a sample is published once the room of the last one was taken.
  Without a line the large request was admitted after 12, 50, 15 and 1 published samples.

## Result

Why the large request starved (read, and inferred from the scheduler):
each published sample woke every waiter at once.
The small ones already running reserved, released into pending and reserved again,
so they took the room back within microseconds, before most woken goroutines ran.
The large one needed 1000 bytes in one compare-and-swap, while a small one fits almost to the last byte,
and losing gave it no advantage at the next sample.

Designs, as the two studies judged them:

| Design | Throughput at 64 goroutines | Invariant it breaks | Verdict |
|---|---|---|---|
| A line for `Reserve`, served by the sampler at publish before others see the room | unchanged | none | both recommend it |
| A subtraction that is undone when it overdraws, instead of a compare-and-swap | estimated 18 to 25 ns | `Available` dips below the truth while one is undone, so callers are refused wrongly | not taken |
| Budget and held amount in two atomic numbers | unchanged | a reservation can be admitted against a budget that was just lowered | rejected by both |
| Releases spread over several numbers | possibly a little better | none, if each reservation is bound to its number in advance | a later experiment |
| Room shared out among processors or callers | estimated 2 to 5 ns | `Available` stops being one number, or costs more than 10 ns | rejected by both |
| Credit a caller takes in advance and spends without the shared number | estimated near linear | `Available` no longer counts that credit, and the API changes | a possible batch API later |

Both studies conclude that one shared number changed by every reservation bounds the total,
so 64 goroutines cannot finish more in total than one:
the cache line holding the number moves from core to core for each change.
Lifting that bound means sharing the room out, which breaks the meaning of `Available`.

Flaws in the code, each checked by the author:

- A `Reserve` that checked the state just before `Close` could wait without end;
  the line, joined under the mutex, removes it.
- A safety margin just below 1, such as 0.9999996, rounded to the whole total.
- In the unsupported mode, `Stats` after `Close` named a tightest term though nothing was sampled.
- While a sample ran, `Stats` left out of the pending amount what the sample had taken.
- A sample read its clock before it took the pending amount, so its recorded start could precede a release it counted.
- The state is checked before the compare-and-swap of a reservation and not inside it:
  a call that saw a healthy state can still reserve just after `Close`.
  This is the semantics of checking first, and it stays.

## Conclusion

The owner chose the line, with every wait of `Reserve` ending by its context,
and accepted 40 ns an operation at 64 goroutines.
The accounting of the available amount, the pending amount and the publication is unchanged.

With the line, `TestReserveFairness` counts from the moment the large request is in line
and publishes a sample once everything granted was released:
it was admitted within 3 published samples in every run, five runs giving 2, 2, 3, 3 and 2.
Three is what the line allows here: 20000 bytes of small requests ahead of it and 10000 coming back per sample.

## Limits

- The designs other than the line were not built, so their costs are the estimates of the two studies.
- One machine; the throughput numbers move with the processor and its cache layout.
- The fairness test publishes samples by hand.
  Under a real interval, released room still comes back once per interval.
- The line does not hold `TryReserve` back,
  so a steady stream of `TryReserve` calls can still take the room before a waiting `Reserve`.
