package main

import (
	"context"
	"fmt"
	"math"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arloliu/oomori"
)

// followWindow is the time over which the breaker reads the collector's share of the processor,
// and for which it puts the fixed limit back once open.
const followWindow = 5 * time.Second

// follower is plan 010's variant: a Go memory limit that follows the room of the container.
// At each interval it sets the limit to what the runtime holds plus the room of the tightest cgroup level,
// less the guard's margin when -follow-margin says so, never above the fixed limit and never under a floor.
// What the runtime holds plus the room of the cgroup is the cgroup's limit less what the others use,
// so a process beside one that grows is pushed towards its live heap: the floor is that heap and what is not heap,
// with -follow-allowance of the live heap on top.
// The breaker puts the fixed limit back for followWindow once the collector took more than -follow-breaker
// of -follow-cores over the last followWindow.
type follower struct {
	g              *oomori.Guard
	fixed, margin  int64
	allowance      float64
	breaker, cores float64

	sets, floors, opens int
	least, most         int64
	setTotal, setMost   time.Duration
	openUntil           time.Time
	gcAt                time.Time
	gcCPU               float64
	last                int64
}

// followSamples are, in order: what the runtime holds from the system with what it released, the released,
// the heap objects, the free heap, the unused heap, the live heap of the last collection, and the collector's processor time.
func followSamples() []metrics.Sample {
	return []metrics.Sample{
		{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"}, {Name: "/gc/heap/live:bytes"},
		{Name: "/cpu/classes/gc/total:cpu-seconds"},
	}
}

// follow runs the follower every interval until done, printing a line a second, and a summary at the end.
func (w *workload) follow(done <-chan struct{}) {
	o := w.o
	total := int64(w.g.Stats().Total) //nolint:gosec // a memory size
	f := &follower{
		g: w.g, fixed: debug.SetMemoryLimit(-1), allowance: o.followAllowance,
		breaker: o.followBreaker, cores: o.followCores, least: math.MaxInt64,
	}
	if o.followMargin {
		m := o.margin
		if m < 0 {
			m = 0.2
		}
		f.margin = int64(m * float64(total))
	}
	t := time.NewTicker(o.interval)
	defer t.Stop()
	start := time.Now()
	printed := time.Time{}
	for {
		select {
		case <-done:
			fmt.Printf("FOLLOW sets=%d floor_held=%d breaker_opens=%d limit_least=%d limit_most=%d set_total_us=%d set_most_us=%d fixed=%d\n",
				f.sets, f.floors, f.opens, f.least, f.most, f.setTotal.Microseconds(), f.setMost.Microseconds(), f.fixed)

			return
		case now := <-t.C:
			line := f.step(now, total)
			if now.Sub(printed) >= time.Second {
				printed = now
				fmt.Printf("LIMIT t_ms=%d %s\n", now.Sub(start).Milliseconds(), line)
			}
		}
	}
}

// step sets the limit for one sample and returns what it read.
func (f *follower) step(now time.Time, total int64) string {
	s := f.g.Stats()
	room := int64(math.MaxInt64)
	for _, lv := range s.Cgroups {
		if lv.Limited {
			room = min(room, int64(lv.Limit)-int64(lv.WorkingSet)) //nolint:gosec // memory sizes
		}
	}
	rt := followSamples()
	metrics.Read(rt)
	u := func(i int) int64 { return int64(rt[i].Value.Uint64()) } //nolint:gosec // memory sizes
	own := u(0) - u(1)
	// What the runtime would hold with nothing but the live heap in it, and the allowance on top.
	floor := own - u(2) - u(3) - u(4) + int64((1+f.allowance)*float64(u(5)))
	limit := f.fixed
	share := 0.0
	if room != math.MaxInt64 {
		limit = min(f.fixed, own+room-f.margin)
	}
	held := limit < floor
	if held {
		limit = min(f.fixed, floor)
		f.floors++
	}
	// The collector's time is updated at the end of a collection (read), which is often enough where it matters.
	if gc := rt[6].Value.Float64(); f.gcAt.IsZero() {
		f.gcAt, f.gcCPU = now, gc
	} else if d := now.Sub(f.gcAt); d >= followWindow {
		share = (gc - f.gcCPU) / (d.Seconds() * f.cores)
		f.gcAt, f.gcCPU = now, gc
		if f.breaker > 0 && share > f.breaker {
			f.opens++
			f.openUntil = now.Add(followWindow)
		}
	}
	if now.Before(f.openUntil) {
		limit = f.fixed
	}
	// A change of under a hundredth of the total is not worth a call.
	if d := limit - f.last; d > total/100 || d < -total/100 {
		before := time.Now()
		debug.SetMemoryLimit(limit)
		took := time.Since(before)
		f.sets++
		f.setTotal += took
		f.setMost = max(f.setMost, took)
		f.last = limit
	}
	f.least, f.most = min(f.least, f.last), max(f.most, f.last)

	return fmt.Sprintf("limit=%d own=%d room=%d floor=%d floor_held=%t open=%t gc_share=%.3f tightest=%q held=%d budget=%d",
		f.last, own, room, floor, held, now.Before(f.openUntil), share, s.Tightest, s.Held, s.Budget)
}

// reclaimer calls Reclaim after a refusal, one caller at a time and no sooner than Reclaim said.
type reclaimer struct {
	mu        sync.Mutex
	at        time.Time
	calls     atomic.Int64
	collected atomic.Int64
}

// afterReject calls Reclaim, unless another worker is in it or the time it gave has not passed.
func (r *reclaimer) afterReject(g *oomori.Guard, limit time.Duration, traced bool) {
	if !r.mu.TryLock() {
		return
	}
	defer r.mu.Unlock()
	if time.Now().Before(r.at) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	got, err := g.Reclaim(ctx)
	r.calls.Add(1)
	if err != nil {
		return
	}
	if got.Collected {
		r.collected.Add(1)
	}
	if traced {
		trace(g, "RECLAIM", fmt.Sprintf("collected=%t retry_ms=%d", got.Collected, got.RetryAfter.Milliseconds()))
	}
	r.at = time.Now().Add(got.RetryAfter)
}

// trace prints one line of what the guard reads now: the wall clock, the budget, what is held in reservations,
// the tightest term, the room of the tightest cgroup level and what the runtime holds from the system.
// The clock orders the lines of two processes, and gives the time of the last admission before a kill.
func trace(g *oomori.Guard, what, more string) {
	s := g.Stats()
	room, used := int64(math.MaxInt64), int64(0)
	for _, lv := range s.Cgroups {
		if r := int64(lv.Limit) - int64(lv.WorkingSet); lv.Limited && r < room { //nolint:gosec // memory sizes
			room, used = r, int64(lv.WorkingSet) //nolint:gosec // a memory size
		}
	}
	rt := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(rt)
	own := int64(rt[0].Value.Uint64() - rt[1].Value.Uint64()) //nolint:gosec // a memory size
	fmt.Printf("%s unix_ms=%d %s budget=%d held=%d tightest=%q room=%d used=%d own=%d\n",
		what, time.Now().UnixMilli(), more, s.Budget, s.Held, s.Tightest, room, used, own)
}
