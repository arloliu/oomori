package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arloliu/oomori"
)

// maxRejectLines is how many of the first rejections are printed with the guard's readings.
const maxRejectLines = 3

// rejectEvery is how many rejections pass between two that are printed after the first few.
const rejectEvery = 500

type workload struct {
	o options
	g *oomori.Guard

	requests, admitted, rejected, stale, falseRejections, hitErrors, allocated atomic.Int64
	printed, frees, lastFree                                                   atomic.Int64
	// asked is the bytes of every request, admitted or not, which -rate paces.
	asked atomic.Int64
	// lastAdmit is when the last request was admitted, in nanoseconds since 1970, and longest the longest time between two.
	lastAdmit, longest atomic.Int64
	waits              atomic.Int64 // sleeps of pace under -pace-waits
	// reclaim calls Reclaim after a rejection under -reclaim-on-reject.
	reclaim reclaimer

	// kept holds the buffers -keep keeps for the whole run, and keptBytes their size.
	keptMu    sync.Mutex
	kept      [][]byte
	keptBytes atomic.Int64
}

// ownHits returns the file that counts the hits of the limit of the process's own cgroup:
// memory.events of cgroup v2, whose max line it is, or memory.failcnt of cgroup v1.
func ownHits() (string, error) {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 {
			continue
		}
		if f[1] == "memory" {
			return "/sys/fs/cgroup/memory" + f[2] + "/memory.failcnt", nil
		}
		if f[0] == "0" && f[1] == "" {
			if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err == nil {
				return "/sys/fs/cgroup" + f[2] + "/memory.events", nil
			}
		}
	}

	return "", errors.New("no memory cgroup in /proc/self/cgroup")
}

func newWorkload(o options, g *oomori.Guard) (*workload, error) {
	switch o.workload {
	case "burst", "steady", "unwritten", "grow", "frag", "drop", "queue", "shed", "fill", "waiters":
	default:
		return nil, fmt.Errorf("unknown workload %q", o.workload)
	}
	if o.guard != "none" && o.guard != "enforce" && o.guard != "shadow" && o.guard != "query" && o.guard != "idle" {
		return nil, fmt.Errorf("unknown guard %q", o.guard)
	}
	if o.keep < 0 || o.keep > 1 {
		return nil, errors.New("-keep must be from 0 to 1")
	}
	if o.size < 2 || o.workers < 1 {
		return nil, errors.New("-size must be at least 2 and -workers at least 1")
	}

	for i, h := range o.hits {
		if h == "own" {
			path, err := ownHits()
			if err != nil {
				return nil, err
			}
			o.hits[i] = path
		}
	}

	return &workload{o: o, g: g}, nil
}

func (w *workload) run() error {
	switch w.o.workload {
	case "unwritten":
		return w.unwritten()
	case "grow":
		return w.grow()
	case "frag":
		return w.frag()
	case "drop":
		return w.drop()
	case "queue":
		return w.queue()
	case "shed":
		return w.shed()
	case "fill":
		return w.fill()
	case "waiters":
		return w.waiters()
	}
	if w.o.laterRatio > 0 {
		time.AfterFunc(w.o.laterAt, func() { setGoLimit(w.o.laterRatio) })
	}
	if w.o.cache > 0 {
		if err := fillCache(w.o.cache); err != nil {
			return err
		}
	}
	var live []byte
	var chain atomic.Pointer[node]
	if w.o.live > 0 {
		if w.o.livePointers {
			chain.Store(newChain(w.o.live))
		} else {
			live = make([]byte, w.o.live)
			touch(live)
		}
	}
	start := time.Now()
	w.lastAdmit.Store(start.UnixNano())
	stop := start.Add(w.o.duration)
	done := make(chan struct{})
	// A killed run leaves its last progress line.
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				w.report("PROGRESS", time.Since(start))
			}
		}
	}()

	if w.o.watch && w.g != nil {
		go w.watchTotal(done)
	}
	if w.o.calls && w.g != nil {
		go w.watchCalls(start, done)
	}
	var wg sync.WaitGroup
	if w.o.quietDrop && w.g != nil {
		wg.Go(func() { w.quietDrop(start, func() { chain.Store(nil) }) })
	}
	for range w.o.workers {
		wg.Go(func() {
			for time.Now().Before(stop) {
				w.quiet(start)
				w.one(w.o.size/2 + rand.Int64N(w.o.size/2+1)) //nolint:gosec // a workload, not a secret
				w.pace(start)
			}
		})
	}
	wg.Wait()
	close(done)
	runtime.KeepAlive(live)
	runtime.KeepAlive(chain.Load())
	w.report("SUMMARY", time.Since(start))

	return nil
}

// pace waits while the workers together have asked for more than -rate allows since start:
// in one sleep, or under -pace-waits in sleeps of -backoff, as often as a refused worker wakes to ask again.
func (w *workload) pace(start time.Time) {
	if w.o.rate <= 0 {
		return
	}
	for {
		asked := float64(w.asked.Load()) / (1 << 20)
		ahead := time.Duration((asked/w.o.rate - time.Since(start).Seconds()) * float64(time.Second))
		if ahead <= 0 {
			return
		}
		if !w.o.paceWaits {
			time.Sleep(ahead)

			return
		}
		w.waits.Add(1)
		time.Sleep(min(ahead, w.o.backoff))
	}
}

// one makes one request of size bytes and, unless the guard refused it under enforce, allocates it.
func (w *workload) one(size int64) {
	w.requests.Add(1)
	w.asked.Add(size)
	if w.o.guard == "idle" {
		time.Sleep(w.o.backoff)

		return
	}
	var r oomori.Reservation
	admitted := true
	if w.g != nil {
		var err error
		if w.o.guard != "query" {
			r, err = w.g.TryReserve(size)
		} else if !w.g.CanAllocate(size) {
			err = oomori.ErrInsufficientMemory
		}
		if err != nil {
			admitted = false
			w.rejected.Add(1)
			if errors.Is(err, oomori.ErrStale) {
				w.stale.Add(1)
			}
			w.printReject(size, err)
			w.freeOnReject()
			if w.o.reclaimOnReject {
				w.reclaim.afterReject(w.g, w.o.duration, w.o.trace)
			}
			if w.o.guard != "shadow" {
				time.Sleep(w.o.backoff)

				return
			}
		}
	}
	if admitted {
		w.admitted.Add(1)
		w.admission(time.Now())
		if w.o.trace && w.g != nil {
			trace(w.g, "ADMIT", fmt.Sprintf("size=%d", size))
		}
	}
	judge := w.o.guard == "shadow" && !admitted
	var before int64
	if judge {
		before = w.hitCount()
	}

	buf := make([]byte, size)
	touch(buf)
	w.allocated.Add(size)
	r.Release() // once the memory has been written
	if w.o.workload == "burst" {
		time.Sleep(w.o.hold)
	}
	if w.o.keep > 0 && rand.Float64() < w.o.keep { //nolint:gosec // a workload, not a secret
		w.keptMu.Lock()
		w.kept = append(w.kept, buf)
		w.keptMu.Unlock()
		w.keptBytes.Add(size)
	}
	runtime.KeepAlive(buf)

	// The buffer is still reachable here, so its life covers both reads.
	if judge {
		after := w.hitCount()
		switch {
		case before < 0 || after < 0:
			w.hitErrors.Add(1)
		case after == before:
			w.falseRejections.Add(1)
		default: // a limit was hit while the buffer lived, so the rejection was right
		}
	}
}

// freeOnReject is the caller's remedy for garbage the guard counts as used:
// debug.FreeOSMemory after a rejection, at most once in -free-on-reject, on a goroutine of its own.
func (w *workload) freeOnReject() {
	if w.o.freeEvery <= 0 {
		return
	}
	nowNano := time.Now().UnixNano()
	last := w.lastFree.Load()
	if nowNano-last < int64(w.o.freeEvery) || !w.lastFree.CompareAndSwap(last, nowNano) {
		return
	}
	w.frees.Add(1)
	go debug.FreeOSMemory()
}

// hitCount returns the hits of a limit counted by every file of -hits, or -1 when one cannot be read.
func (w *workload) hitCount() int64 {
	var sum int64
	for _, path := range w.o.hits {
		data, err := os.ReadFile(path)
		if err != nil {
			return -1
		}
		text := string(data)
		if strings.HasSuffix(path, "memory.events") {
			text = ""
			for line := range strings.SplitSeq(string(data), "\n") {
				if v, ok := strings.CutPrefix(line, "max "); ok {
					text = v
				}
			}
		}
		n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return -1
		}
		sum += n
	}

	return sum
}

func (w *workload) printReject(size int64, err error) {
	// The first few, then one in every rejectEvery, so a long stall shows what keeps it.
	if n := w.printed.Add(1); n > maxRejectLines && n%rejectEvery != 0 {
		return
	}
	s := w.g.Stats()
	var levels []string
	for _, lv := range s.Cgroups {
		levels = append(levels, fmt.Sprintf("%s:limit=%d,usage=%d,ws=%d", lv.Path, lv.Limit, lv.Usage, lv.WorkingSet))
	}
	rt := []metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/released:bytes"}, {Name: "/gc/heap/live:bytes"}, {Name: "/gc/cycles/total:gc-cycles"},
	}
	metrics.Read(rt)
	fmt.Printf("REJECT size=%d err=%q available=%d held=%d budget=%d tightest=%q total=%d levels=%s"+
		" go_objects=%d go_free=%d go_released=%d go_live=%d gcs=%d\n",
		size, err, s.Available, s.Held, s.Budget, s.Tightest, s.Total, strings.Join(levels, ";"),
		rt[0].Value.Uint64(), rt[1].Value.Uint64(), rt[2].Value.Uint64(), rt[3].Value.Uint64(), rt[4].Value.Uint64())
}

func (w *workload) report(what string, elapsed time.Duration) {
	mib := float64(w.allocated.Load()) / (1 << 20)
	gc := []metrics.Sample{
		{Name: "/cpu/classes/gc/total:cpu-seconds"}, {Name: "/gc/cycles/forced:gc-cycles"}, {Name: "/gc/cycles/total:gc-cycles"},
		{Name: "/sched/pauses/total/gc:seconds"},
	}
	metrics.Read(gc)
	p99, most := pauses(gc[3].Value.Float64Histogram())
	// The time since the last admission counts too: a process that is never admitted again has the longest of all.
	longest := max(w.longest.Load(), time.Now().UnixNano()-w.lastAdmit.Load())
	line := fmt.Sprintf("%s elapsed=%v requests=%d admitted=%d rejected=%d stale=%d false_rejections=%d hit_errors=%d frees=%d allocated_mib=%.0f kept_mib=%.0f mib_per_s=%.1f"+
		" gc_cpu_s=%.3f forced_gcs=%d gcs=%d pause_p99_ms=%.3f pause_max_ms=%.3f no_admit_max_ms=%d waits=%d",
		what, elapsed.Round(time.Millisecond), w.requests.Load(), w.admitted.Load(), w.rejected.Load(), w.stale.Load(),
		w.falseRejections.Load(), w.hitErrors.Load(), w.frees.Load(), mib, float64(w.keptBytes.Load())/(1<<20), mib/elapsed.Seconds(),
		gc[0].Value.Float64(), gc[1].Value.Uint64(), gc[2].Value.Uint64(), p99*1000, most*1000, longest/int64(time.Millisecond), w.waits.Load())
	if w.g != nil {
		s := w.g.Stats()
		line += fmt.Sprintf(" state=%v tightest=%q total=%d free_calls=%d free_helped=%d reclaims=%d reclaims_collected=%d",
			s.State, s.Tightest, s.Total, s.FreeCalls, s.FreeCallsHelped, w.reclaim.calls.Load(), w.reclaim.collected.Load())
		if what == "SUMMARY" {
			line += fmt.Sprintf(" own_gap=%q", ownGap())
		}
	}
	fmt.Println(line)
}

// watchTotal prints the guard's total whenever it changes, polled every 5 ms, until done.
func (w *workload) watchTotal(done <-chan struct{}) {
	var last uint64
	for {
		select {
		case <-done:
			return
		case <-time.After(5 * time.Millisecond):
		}
		if t := w.g.Stats().Total; t != last {
			fmt.Printf("TOTAL unix_ms=%d total=%d\n", time.Now().UnixMilli(), t)
			last = t
		}
	}
}

// fillCache writes a file of size bytes beside the binary's working directory and reads it back,
// so the page cache of the cgroup holds about that much; the file is removed after.
func fillCache(size int64) error {
	f, err := os.CreateTemp("", "oom-cache-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	defer func() { _ = f.Close() }()
	chunk := make([]byte, 1<<20)
	for written := int64(0); written < size; written += int64(len(chunk)) {
		if _, err := f.Write(chunk); err != nil {
			return err
		}
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	for {
		if _, err := f.Read(chunk); err != nil {
			break
		}
	}
	fmt.Printf("CACHE bytes=%d\n", size)

	return nil
}

// touch writes one byte in every page, so the kernel charges the whole buffer.
func touch(b []byte) {
	for i := 0; i < len(b); i += 4096 {
		b[i] = 1
	}
}

// node is one link of a live heap rich in pointers: 64 bytes, one of them a pointer the collector follows.
type node struct {
	next *node
	pad  [56]byte
}

// newChain returns a list of nodes holding about size bytes, so that every collection walks all of them.
func newChain(size int64) *node {
	var head *node
	for range size / 64 {
		head = &node{next: head}
	}

	return head
}

// pauses returns the 99th percentile and the most of the pauses a histogram holds, each the upper bound of its bucket, in seconds.
func pauses(h *metrics.Float64Histogram) (p99, most float64) {
	var total uint64
	for _, c := range h.Counts {
		total += c
	}
	var seen uint64
	for i, c := range h.Counts {
		if c == 0 {
			continue
		}
		seen += c
		if p99 == 0 && seen*100 >= total*99 {
			p99 = h.Buckets[i+1]
		}
		most = h.Buckets[i+1]
	}

	return p99, most
}
