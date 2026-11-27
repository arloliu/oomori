package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"syscall"
	"time"
)

const pageSize = 4096

// node is the object of a live heap rich in pointers: 64 bytes, one of them a pointer the collector follows.
type node struct {
	next *node
	_    [7]uint64
}

// heapState is what the runtime holds, read in one metrics.Read.
type heapState struct {
	counted, free, objects, live int64
}

// What debug.FreeOSMemory can return lies between the free heap not yet returned, which it returns whole,
// and that plus every object, should all of them be garbage.
// The objects beyond those live at the last collection are an estimate between the two, not a bound:
// an object made since then and still live counts as garbage, and one live then and dropped since counts as live.
func (h heapState) lower() int64    { return h.free }
func (h heapState) estimate() int64 { return h.free + h.objects - h.live }
func (h heapState) upper() int64    { return h.free + h.objects }

func heapSamples() []metrics.Sample {
	return []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/sched/pauses/total/gc:seconds"},
	}
}

func readHeap(s []metrics.Sample) (heapState, error) {
	metrics.Read(s)
	for _, x := range s[:5] {
		if x.Value.Kind() != metrics.KindUint64 {
			return heapState{}, fmt.Errorf("runtime metric %s is not supported", x.Name)
		}
	}
	v := func(i int) int64 { return int64(s[i].Value.Uint64()) } //nolint:gosec // far below 2^63

	return heapState{counted: v(0) - v(1), free: v(2), objects: v(3), live: v(4)}, nil
}

// pauses copies the counts of the histogram of the collector's stop-the-world pauses.
func pauses(s []metrics.Sample) []uint64 {
	return append([]uint64(nil), s[5].Value.Float64Histogram().Counts...)
}

// widestPause is the upper edge of the highest bucket that gained a pause between before and after.
func widestPause(s []metrics.Sample, before, after []uint64) time.Duration {
	h := s[5].Value.Float64Histogram()
	for i := len(after) - 1; i >= 0; i-- {
		if after[i] > before[i] {
			return time.Duration(h.Buckets[i+1] * float64(time.Second))
		}
	}

	return 0
}

// touch writes one byte in every page, so the buffer is resident.
func touch(b []byte) {
	for i := 0; i < len(b); i += pageSize {
		b[i] = 1
	}
}

// liveHeap makes a live heap of about size bytes, as buffers of 1 MiB or as nodes of 64 bytes.
func liveHeap(shape string, size int64) (any, error) {
	switch shape {
	case "bytes":
		bufs := make([][]byte, size>>20)
		for i := range bufs {
			bufs[i] = make([]byte, 1<<20)
			touch(bufs[i])
		}

		return bufs, nil
	case "pointers":
		nodes := make([]*node, size/64)
		for i := range nodes {
			nodes[i] = &node{}
			if i > 0 {
				nodes[i].next = nodes[i-1]
			}
		}

		return nodes, nil
	}

	return nil, fmt.Errorf("unknown shape %q", shape)
}

// garbage makes size bytes in buffers of 64 MiB, writes every page and drops them.
// With collected, a collection runs while they are still held, so they count as live at the last collection when dropped,
// as the buffers of a stalled Reserve's line do.
func garbage(size int64, collected bool) {
	bufs := make([][]byte, size>>26)
	for i := range bufs {
		bufs[i] = make([]byte, 1<<26)
		touch(bufs[i])
		if !collected {
			bufs[i] = nil
		}
	}
	if collected {
		runtime.GC() //nolint:revive // the collection is what is measured
		runtime.KeepAlive(bufs)
	}
}

// offHeap maps size bytes of anonymous memory outside the Go heap and writes every page, as cgo or a mapped file would hold.
func offHeap(size int64) ([]byte, error) {
	b, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, fmt.Errorf("mmap: %w", err)
	}
	touch(b)

	return b, nil
}

// lateness runs a goroutine that sleeps 1 ms at a time and records the worst delay past each wake-up until stop is called.
func lateness() (stop func() time.Duration) {
	done := make(chan struct{})
	var worst time.Duration
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			began := time.Now()
			time.Sleep(time.Millisecond)
			worst = max(worst, time.Since(began)-time.Millisecond)
		}
	})

	return func() time.Duration {
		close(done)
		wg.Wait()

		return worst
	}
}

func swapped() string {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return "unknown"
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "VmSwap:"); ok {
			return strings.Join(strings.Fields(v), " ")
		}
	}

	return "unknown"
}

// readCost times one metrics.Read of the guard's three samples, and of those and the three the bounds above need.
func readCost() (three, six time.Duration) {
	const n = 100000
	time1 := func(s []metrics.Sample) time.Duration {
		began := time.Now()
		for range n {
			metrics.Read(s)
		}

		return time.Since(began) / n
	}
	guard := []metrics.Sample{
		{Name: "/gc/gomemlimit:bytes"}, {Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"},
	}
	more := append(append([]metrics.Sample(nil), guard...),
		metrics.Sample{Name: "/memory/classes/heap/free:bytes"},
		metrics.Sample{Name: "/memory/classes/heap/objects:bytes"},
		metrics.Sample{Name: "/gc/heap/live:bytes"})

	return time1(guard), time1(more)
}

// freeMode measures debug.FreeOSMemory with a live heap of live bytes in the given shape:
// calls times, each after making and dropping drop bytes of garbage, or with drop bytes held outside the Go heap;
// with collected, a collection runs before the garbage is dropped.
// Each call prints its wall and processor time, the widest stop-the-world pause it gained,
// the worst lateness of a goroutine that wakes every millisecond,
// and the bounds and the estimate of what it can return, read before the call, beside what the counted memory fell by.
func freeMode(shape string, live, drop int64, calls int, off, collected bool) error {
	s := heapSamples()
	began := time.Now()
	heap, err := liveHeap(shape, live)
	if err != nil {
		return err
	}
	debug.FreeOSMemory()
	h, err := readHeap(s)
	if err != nil {
		return err
	}
	fmt.Printf("mode=free shape=%s collected=%v gomaxprocs=%d live=%dMiB made_in=%v counted=%dMiB swap=%s\n",
		shape, collected, runtime.GOMAXPROCS(0), h.live>>20, time.Since(began).Round(time.Millisecond), h.counted>>20, swapped())

	var held []byte
	if off {
		if held, err = offHeap(drop); err != nil {
			return err
		}
	}
	for i := range calls {
		if !off {
			garbage(drop, collected)
		}
		before, err := readHeap(s)
		if err != nil {
			return err
		}
		pBefore := pauses(s)
		cBefore, err := cpuTime()
		if err != nil {
			return err
		}
		stop := lateness()
		t := time.Now()
		debug.FreeOSMemory()
		wall := time.Since(t)
		late := stop()
		cAfter, err := cpuTime()
		if err != nil {
			return err
		}
		after, err := readHeap(s)
		if err != nil {
			return err
		}
		fmt.Printf("call=%d wall=%v cpu=%v widest_pause=%v late=%v lower=%dMiB estimate=%dMiB upper=%dMiB counted_fell=%dMiB\n",
			i, wall.Round(100*time.Microsecond), cAfter.sub(cBefore).total().Round(100*time.Microsecond),
			widestPause(s, pBefore, pauses(s)), late.Round(100*time.Microsecond),
			before.lower()>>20, before.estimate()>>20, before.upper()>>20, (before.counted-after.counted)>>20)
	}
	three, six := readCost()
	fmt.Printf("metrics_read three=%v six=%v swap=%s\n", three, six, swapped())
	runtime.KeepAlive(heap)
	runtime.KeepAlive(held)

	return nil
}
