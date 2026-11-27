# How long does debug.FreeOSMemory take with a large live heap, and can the runtime tell beforehand whether it helps?

- Date: 2026-11-27
- Kind: measurement on one development machine
- Machine: Linux 6.17, 32 hardware threads, 62 GiB, cgroup v2, Go 1.26.8
- Probe: `kerneltest/probe/guard`, mode `free`,
  each run in a transient user scope with `MemorySwapMax=0` and a memory limit of the live heap and 4 GiB, 6 GiB for 16 GiB

Superseded in part: the guard now spaces its calls from the end of the last one and backs off while they do not help, as [the design](../design.md#go-runtime-layer) says.

## Question

[The remedy's report](2026-11-27-free-os-memory.md) measured calls of at most 72 ms with a live heap of about 1 GiB of buffers.
How long does a call take, and what does it cost the rest of the process, with a larger live heap,
one rich in pointers, and the two processors of the target guests?
Can the runtime's metrics tell, before a call, whether it will give back enough for the first waiter in line,
so that a line stuck on memory outside the Go heap does not cost a full collection every stale age?

## Method

- A live heap of 1, 4, 8 and 16 GiB, in one of two shapes:
  buffers of 1 MiB with one byte written in every page, or nodes of 64 bytes each holding a pointer to the one before,
  which the collector has to follow; the second shape is about 12% larger than asked, by the slice that holds the nodes.
- Before each of 3 calls, 1 GiB of garbage: 16 buffers of 64 MiB, every page written, dropped.
  In a second pass a collection ran while they were still held, so they were live at the last collection when dropped,
  as the buffers of the stalled runs were.
  In a third the 1 GiB was mapped outside the Go heap and held, as memory of cgo or a mapped file would be.
- `GOMAXPROCS` of 2, as on the guests, and 32.
- Per call: wall time; processor time of the process; the widest stop-the-world pause the collector added,
  from `/sched/pauses/total/gc:seconds`; the worst lateness of a goroutine that sleeps 1 ms at a time;
  and how far the runtime's counted memory, its total minus what it released, fell.
- Read before each call, what the call could return:
  the free heap not yet returned (`/memory/classes/heap/free:bytes`), which it returns whole;
  an estimate, that and the heap objects beyond those live at the last collection
  (`/memory/classes/heap/objects:bytes` minus `/gc/heap/live:bytes`);
  and the upper bound, the free heap and every object.
- The cost of one `metrics.Read` of the guard's three samples, and of those and the three more these need:
  100000 reads each.

No run swapped: `VmSwap` stayed at 0 and the machine's free swap was unchanged.

## Result

With 1 GiB of garbage on the heap the counted memory fell by 959 to 1027 MiB a call.
The first pass, garbage dropped after the last collection, three calls a row:

| Live heap | `GOMAXPROCS` | Wall time per call | Processor time per call | Worst lateness of a 1 ms sleeper | Widest pause |
|---|---|---|---|---|---|
| buffers, 1 to 16 GiB | 2 | 18 to 23 ms | 19 to 25 ms | 0.9 ms | 0.08 ms |
| buffers, 1 to 16 GiB | 32 | 19 to 33 ms | 20 to 36 ms | 0.5 ms | 0.11 ms |
| nodes, 1.1 GiB | 2 | 210 to 223 ms | 0.40 to 0.42 s | 34 ms | 0.08 ms |
| nodes, 4.5 GiB | 2 | 485 to 492 ms | 0.95 to 0.96 s | 39 ms | 0.05 ms |
| nodes, 9 GiB | 2 | 0.93 to 1.03 s | 1.85 to 2.03 s | 39 ms | 0.16 ms |
| nodes, 18 GiB | 2 | 1.9 to 3.2 s | 3.8 to 6.4 s | 39 ms | 0.16 ms |
| nodes, 1.1 GiB | 32 | 66 to 89 ms | 0.67 to 0.79 s | 18 ms | 0.08 ms |
| nodes, 4.5 GiB | 32 | 167 to 175 ms | 2.7 to 2.8 s | 10 ms | 0.11 ms |
| nodes, 9 GiB | 32 | 309 to 314 ms | 5.4 to 5.8 s | 26 ms | 0.13 ms |
| nodes, 18 GiB | 32 | 611 to 626 ms | 11.5 to 11.7 s | 24 ms | 0.11 ms |

What the call could return, read before it, against what the counted memory fell by, `GOMAXPROCS` of 2:

| Garbage | Live heap | Free heap | Estimate | Upper bound | Fell by |
|---|---|---|---|---|---|
| dropped after the last collection | buffers, 1 GiB | 960 MiB | 960 MiB | 2048 MiB | 1022 to 1024 MiB |
| dropped after the last collection | buffers, 4 to 16 GiB | 0 | 1023 MiB | live and 1 GiB | 1023 to 1024 MiB |
| dropped after the last collection | nodes, 1.1 GiB | 704 to 768 MiB | 767 to 768 MiB | 2112 to 2176 MiB | 960 to 1023 MiB |
| dropped after the last collection | nodes, 4.5 to 18 GiB | 0 | 1023 MiB | live and 1 GiB | 1023 to 1024 MiB |
| live at the last collection, then dropped | buffers, 1 GiB | 0 | 0 | 2048 MiB | 1024 MiB |
| live at the last collection, then dropped | nodes, 4.5 GiB | 0 | 0 | 5632 MiB | 1025 to 1027 MiB |
| held outside the Go heap | buffers, 1 GiB | 0 | -1 MiB | 1024 MiB | 0 |
| held outside the Go heap | nodes, 4.5 GiB | 0 | -1 MiB | 4608 MiB | 0, in 517 to 588 ms each |

With the garbage live at the last collection the calls took 23 to 25 ms over buffers of 1 GiB and 468 to 473 ms over 4.5 GiB of nodes.

One `metrics.Read`: 153 to 158 ns for the guard's three samples and 172 to 199 ns for six, at `GOMAXPROCS` of 2;
191 to 199 ns and 208 to 217 ns at 32.

## Conclusion

A call costs what marking the live heap costs.
With a heap of buffers, which hold no pointers, it took about 20 ms at any size up to 16 GiB:
the time goes to returning the 1 GiB of garbage, not to the live heap.
With a heap of pointers it grew with the heap:
at two processors about 0.5 s for 4.5 GiB, 1 s for 9 GiB and 2 to 3 s for 18 GiB,
with both processors busy for the whole call;
at 32 processors about a third of that in wall time, with up to 11.7 s of processor time a call.
The stop-the-world pauses stayed below 0.2 ms; the cost to the rest of the process is the processors the marking takes,
which made a goroutine that sleeps 1 ms wake up to 39 ms late at two processors.

At two processors and a live heap of pointers of about 9 GiB or more,
a call lasts as long as the stale age at 100 ms, 1 s, or longer.
The guard spaces its calls from the moment it asks for one, not from when the last one ended,
and keeps one request while a call runs, so such calls would follow one another without a gap
while the first waiter stays in line:
`TestFreeOSMemoryRunsApartFromTheSampler` shows a request made during a call starting as soon as the call returns.
A line that keeps getting new first waiters, as under contention, triggers a call every stale age as well,
so this holds whether the calls help or not.

The runtime's metrics cannot tell beforehand whether a call will help.
The free heap is returned whole, but is 0 whenever the garbage has not been collected yet, which is the stall itself.
The estimate from the objects live at the last collection came within 1 MiB for garbage made after that collection,
or fell short by up to 256 MiB where a collection ran while the garbage was made,
and 0 for garbage that was live at it and dropped since, which is the shape of the stalled runs:
there the call returned 1 GiB.
The upper bound counts the live heap,
so it rules a call out only when the whole Go heap is smaller than what the line lacks.
With the 1 GiB held outside the heap every measure read 0 or -1 MiB and the call returned nothing,
which with 4.5 GiB of live nodes still cost about 0.5 s of two processors.
What a call returned is known after it, from two reads of about 0.2 µs each.

## Limits

- One machine; the shapes are synthetic, and a real heap lies between buffers and nodes of 64 bytes.
- The target guests have 4 GiB, so heaps of this size were not run there; two processors were emulated with `GOMAXPROCS`.
- The passes with garbage live at the last collection and held outside the heap ran at `GOMAXPROCS` of 2 and two sizes only.
- Calls longer than the stale age were not run inside a guard; their ordering rests on the code and its unit test.
- The lateness is that of one goroutine sleeping 1 ms, not of a real workload.
