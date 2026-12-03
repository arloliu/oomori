package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"time"

	"github.com/arloliu/oomori"
)

// setGoLimit sets GOMEMLIMIT to ratio of oomori.TotalMemory, as memlimit does, and prints it.
func setGoLimit(ratio float64) {
	total, err := oomori.TotalMemory()
	if err != nil {
		fmt.Println("GOMEMLIMIT error:", err)

		return
	}
	limit := int64(ratio * float64(total))
	debug.SetMemoryLimit(limit)
	fmt.Printf("GOMEMLIMIT unix_ms=%d limit=%d\n", time.Now().UnixMilli(), limit)
}

// unwritten reserves -size bytes, allocates them without writing, releases the reservation,
// waits until a sample begun after the release is published, and reserves -size bytes again;
// then it writes both buffers. A second admission is an over-admission of -size bytes,
// unless -write-first wrote the first buffer before its release.
func (w *workload) unwritten() error {
	if w.g == nil {
		return errors.New("the unwritten workload needs a guard")
	}
	step := func(name string) {
		s := w.g.Stats()
		fmt.Printf("STEP %s available=%d budget=%d held=%d tightest=%q total=%d\n",
			name, s.Available, s.Budget, s.Held, s.Tightest, s.Total)
	}
	// Three intervals: the sample under way at the release, and one begun after it, are both published by then.
	settle := func() { time.Sleep(3 * w.o.interval) }

	step("start")
	r1, err := w.g.TryReserve(w.o.size)
	if err != nil {
		fmt.Printf("UNWRITTEN write_first=%t first_admitted=false second_admitted=false size=%d err=%q\n", w.o.writeFirst, w.o.size, err)

		return nil
	}
	first := make([]byte, w.o.size)
	if w.o.writeFirst {
		touch(first)
	}
	r1.Release()
	settle()
	step("after release")

	r2, err := w.g.TryReserve(w.o.size)
	second := err == nil
	var other []byte
	if second {
		other = make([]byte, w.o.size)
		touch(other)
	}
	touch(first)
	r2.Release()
	settle()
	step("after writing")
	fmt.Printf("UNWRITTEN write_first=%t first_admitted=true second_admitted=%t size=%d\n", w.o.writeFirst, second, w.o.size)
	runtime.KeepAlive(first)
	runtime.KeepAlive(other)

	return nil
}

// grow allocates -size bytes every 20 ms and keeps all of them, until the kernel kills the process,
// printing every 100 ms what it holds, the cgroup's memory.current and its memory.pressure.
func (w *workload) grow() error {
	dir, err := ownDir()
	if err != nil {
		return err
	}
	var held [][]byte
	start := time.Now()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for i := 0; time.Since(start) < w.o.duration; i++ {
		b := make([]byte, w.o.size)
		touch(b)
		held = append(held, b)
		if i%5 == 0 {
			current, _ := os.ReadFile(dir + "/memory.current")
			pressure, _ := os.ReadFile(dir + "/memory.pressure")
			fmt.Printf("PRESSURE t_ms=%d held_mib=%d current=%s %s\n", time.Since(start).Milliseconds(), int64(len(held))*w.o.size>>20,
				strings.TrimSpace(string(current)), strings.Join(strings.Fields(string(pressure)), " "))
		}
		<-tick.C
	}
	runtime.KeepAlive(held)

	return nil
}

// ownDir returns the directory of the process's own cgroup on cgroup v2.
func ownDir() (string, error) {
	path, err := ownHits()
	if err != nil {
		return "", err
	}
	dir, ok := strings.CutSuffix(path, "/memory.events")
	if !ok {
		return "", errors.New("the grow workload needs cgroup v2")
	}

	return dir, nil
}

// frag keeps -live bytes in pieces of -size bytes and drops as many again, collects, and then makes one request of -request bytes.
// With -interleave the dropped pieces lie between the kept ones, so the free heap is in pieces of -size bytes;
// without it the dropped pieces follow the kept ones, so the free heap is in one run.
// It prints the Go runtime's and the cgroup's readings before and after the request.
func (w *workload) frag() error {
	n := int(w.o.live / w.o.size)
	all := make([][]byte, 2*n)
	for i := range all {
		all[i] = make([]byte, w.o.size)
		touch(all[i])
	}
	var kept [][]byte
	for i, b := range all {
		if w.o.interleave && i%2 == 1 || !w.o.interleave && i < n {
			kept = append(kept, b)
		}
	}
	// all is dead from here, so the collection frees the pieces not kept.
	runtime.GC() //nolint:revive // the free heap the request is weighed against is made by a collection
	// Three intervals: a sample begun after the collection is published by then.
	time.Sleep(3 * w.o.interval)
	before := fragReadings()
	admitted := true
	var r oomori.Reservation
	if w.g != nil {
		var err error
		if r, err = w.g.TryReserve(w.o.request); err != nil {
			admitted = false
		}
	}
	var big []byte
	if admitted {
		big = make([]byte, w.o.request)
		touch(big)
	}
	r.Release()
	time.Sleep(3 * w.o.interval)
	after := fragReadings()
	fmt.Printf("FRAG interleave=%t piece=%d live=%d request=%d admitted=%t"+
		" free_before=%d released_before=%d total_before=%d usage_before=%d"+
		" free_after=%d released_after=%d total_after=%d usage_after=%d grew_usage=%d grew_total=%d\n",
		w.o.interleave, w.o.size, w.o.live, w.o.request, admitted,
		before[1], before[2], before[0], before[3], after[1], after[2], after[0], after[3],
		int64(after[3])-int64(before[3]), int64(after[0])-int64(before[0])) //nolint:gosec // readings below 2^63
	runtime.KeepAlive(kept)
	runtime.KeepAlive(big)

	return nil
}

// fragReadings returns the runtime's mapped total, its free heap, its released heap, and the cgroup's usage, or 0 when that cannot be read.
func fragReadings() [4]uint64 {
	rt := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/free:bytes"}, {Name: "/memory/classes/heap/released:bytes"},
	}
	metrics.Read(rt)
	var usage uint64
	if path, err := ownHits(); err == nil {
		dir := path[:strings.LastIndex(path, "/")]
		file := "/memory.current"
		if strings.HasSuffix(path, "memory.failcnt") {
			file = "/memory.usage_in_bytes"
		}
		if data, err := os.ReadFile(dir + file); err == nil {
			usage, _ = strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
		}
	}

	return [4]uint64{rt[0].Value.Uint64(), rt[1].Value.Uint64(), rt[2].Value.Uint64(), usage}
}

// drop holds -live as a cache, in pieces of -size or as a list of nodes, live through a collection and for -hold-cache;
// then drops it and asks for -request, by TryReserve every interval or by one Reserve, for at most -duration.
// It prints how long after the drop the request was admitted, the collections by then and by the end,
// the guard's calls before the drop and after, and how long before the drop the last collection ended.
func (w *workload) drop() error {
	if w.g == nil {
		return errors.New("the drop workload needs a guard")
	}
	var cache [][]byte
	var chain *node
	if w.o.livePointers {
		chain = newChain(w.o.live)
	} else {
		for range w.o.live / w.o.size {
			b := make([]byte, w.o.size)
			touch(b)
			cache = append(cache, b)
		}
	}
	// The cache is live at this collection, so it is in the live heap until the next.
	runtime.GC() //nolint:revive // the live heap the guard's estimate starts from is made by a collection
	time.Sleep(3*w.o.interval + w.o.holdCache)
	atDrop := w.g.Stats()
	held := atDrop.FreeCalls
	runtime.KeepAlive(cache)
	runtime.KeepAlive(chain)
	forced, cycles := collections()
	// How long before the drop the last collection ended: the runtime starts one of its own 2 minutes after.
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	quiet := time.Since(time.Unix(0, int64(ms.LastGC))) //nolint:gosec // nanoseconds since 1970
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), w.o.duration)
	defer cancel()
	var r oomori.Reservation
	var err error
	if w.o.wait == "reserve" {
		r, err = w.g.Reserve(ctx, w.o.request)
	} else {
		for {
			if r, err = w.g.TryReserve(w.o.request); err == nil || ctx.Err() != nil {
				break
			}
			time.Sleep(w.o.interval)
		}
	}
	after := time.Since(start)
	// Read before the request is allocated, which may start a collection of its own:
	// an unforced collection by now is the runtime's, since the guard's calls are forced ones.
	forcedAt, cyclesAt := collections()
	if err == nil {
		big := make([]byte, w.o.request)
		touch(big)
		runtime.KeepAlive(big)
	}
	r.Release()
	forcedAfter, cyclesAfter := collections()
	s := w.g.Stats()
	fmt.Printf("DROP wait=%s hold=%s pointers=%t live=%d request=%d admitted=%t after_ms=%d forced_gcs=%d gcs=%d"+
		" calls_held=%d helped_held=%d calls_after=%d helped=%d quiet_ms=%d forced_at=%d gcs_at=%d\n",
		w.o.wait, w.o.holdCache, w.o.livePointers, w.o.live, w.o.request, err == nil, after.Milliseconds(),
		forcedAfter-forced, cyclesAfter-cycles, held, atDrop.FreeCallsHelped, s.FreeCalls-held, s.FreeCallsHelped, quiet.Milliseconds(),
		forcedAt-forced, cyclesAt-cycles)

	return nil
}

// collections returns the forced collections and all the collections the runtime has completed.
func collections() (forced, all uint64) {
	s := []metrics.Sample{{Name: "/gc/cycles/forced:gc-cycles"}, {Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(s)

	return s[0].Value.Uint64(), s[1].Value.Uint64()
}
