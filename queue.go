package oomori

import (
	"time"

	"github.com/arloliu/oomori/internal/cgroup"
)

// waiter is one call to Reserve that waits in line for room.
// Its fields other than bytes and done are guarded by mu, and are final once done is closed.
type waiter struct {
	bytes int64
	// done is closed once the waiter is decided.
	done chan struct{}
	// decided is true once the waiter was granted, or given err by a change to stale or closed.
	decided bool
	granted bool
	// err is ErrClosed or ErrStale, or nil for a zero Reservation under StaleAdmit.
	err error
}

// publish applies a successful sample: the available amount gets, in one step,
// the change in budget plus what the sample took from pending, less what it hands to the line first.
// The caller holds mu, or is a test with no line.
func (g *guard) publish(budget, took int64) {
	delta := budget - g.budget.Load() + took
	// A negative amount does not change until this publish, since no reservation succeeds against it,
	// so the line may take only what is left of delta once that is paid.
	free := max(delta+min(g.available.Load(), 0), 0)
	taken := g.serve(budget, func(n int64) bool {
		if n > free {
			return false
		}
		free -= n

		return true
	})
	g.available.Add(delta - taken)
	g.budget.Store(budget)
	// What the share of delta did not cover may still fit in the room that was there before.
	g.serveRoom()
	g.watchHead()
}

// maxFreeGap is the most the time between two calls to return memory grows to:
// the period of the runtime's forced collection.
const maxFreeGap = 2 * time.Minute

// watchHead counts the publishes the first waiter in line has waited through,
// and asks for free memory to be returned to the system once it has waited two.
// A call starts no sooner than the gap after the last one ended.
// The gap doubles, up to maxFreeGap,
// when the waiter a call ran for still waits in front at the first sample begun after it,
// and returns to the stale age when any waiter in line is admitted; one that gives up changes nothing.
// The caller holds mu, with lastSuccess set to the start of the sample being published.
func (g *guard) watchHead() {
	if g.admitted != g.admittedSeen {
		g.freeGap, g.admittedSeen = 0, g.admitted
	}
	if len(g.queue) == 0 {
		g.head, g.headWaits = nil, 0

		return
	}
	if g.queue[0] != g.head {
		g.head, g.headWaits = g.queue[0], 0
	}
	g.headWaits++
	if !g.cfg.freeOS {
		return
	}
	if g.freeFor != nil && !g.freeing && !g.lastSuccess.Before(g.lastFree) {
		if g.head == g.freeFor {
			g.freeGap = min(2*g.gap(), max(maxFreeGap, g.cfg.staleAge))
		}
		g.freeFor = nil
	}
	if g.freeing || g.headWaits < 2 {
		return
	}
	if !g.lastFree.IsZero() && g.seams.clock.now().Sub(g.lastFree) < g.gap() {
		return
	}
	g.freeing, g.freeFor = true, g.head
	// freeing keeps the channel empty until the call ends, so this never blocks.
	g.freeReq <- struct{}{}
}

// watchRoom asks for free memory to be returned to the system
// when the available amount is less than the most the Go runtime could give back,
// and that is at least a hundredth of the total.
// When the heap is live, a call gives nothing back, and the doubling gap keeps such calls rare.
// It shares the spacing of watchHead: no call while one runs, none sooner than the gap after the last ended.
// The first sample begun after a call it asked for judges it:
// the gap doubles, up to maxFreeGap, when no more room is available than when it asked,
// and returns to the stale age when more is.
// The caller holds mu, with lastSuccess set to the start of the sample being published.
func (g *guard) watchRoom(s sampled) {
	if !g.cfg.freeOS {
		return
	}
	room := g.available.Load()
	if g.forRoom && !g.freeing && !g.lastSuccess.Before(g.lastFree) {
		if room > g.roomAtCall {
			g.freeGap = 0
			g.freeHelped.Add(1)
		} else {
			g.freeGap = min(2*g.gap(), max(maxFreeGap, g.cfg.staleAge))
		}
		g.forRoom = false
	}
	if g.freeing || s.reclaimable < s.total/100 || room >= int64(min(s.reclaimable, cgroup.MaxBytes)) { //nolint:gosec // at most 2^60
		return
	}
	if !g.lastFree.IsZero() && g.seams.clock.now().Sub(g.lastFree) < g.gap() {
		return
	}
	g.freeing, g.forRoom, g.roomAtCall = true, true, room
	// freeing keeps the channel empty until the call ends, so this never blocks.
	g.freeReq <- struct{}{}
}

// gap is the least time from the end of one call to return memory to the start of the next.
// The caller holds mu.
func (g *guard) gap() time.Duration {
	if g.freeGap == 0 {
		return g.cfg.staleAge
	}

	return g.freeGap
}

// serveRoom grants the waiters in order against the available amount, each by one compare-and-swap.
// The caller holds mu.
func (g *guard) serveRoom() {
	g.serve(g.budget.Load(), func(n int64) bool {
		_, ok := g.reserveRoom(n)

		return ok
	})
}

// serve grants the waiters in order while take admits them, and stops at the first one that take refuses.
// A waiter asking for more than the whole budget is passed over and keeps its place.
// The caller holds mu.
//
// Returns:
//   - int64: the bytes granted
func (g *guard) serve(budget int64, take func(int64) bool) int64 {
	if len(g.queue) == 0 {
		return 0
	}
	var taken int64
	kept := g.queue[:0]
	stopped := false
	for _, w := range g.queue {
		if stopped || w.bytes > budget {
			kept = append(kept, w)

			continue
		}
		if !take(w.bytes) {
			stopped = true
			kept = append(kept, w)

			continue
		}
		taken += w.bytes
		w.decided, w.granted = true, true
		g.admitted++
		close(w.done)
	}
	g.setQueue(kept)

	return taken
}

// drain decides every waiter with err, on a change to stale or closed.
// The caller holds mu.
func (g *guard) drain(err error) {
	for _, w := range g.queue {
		w.decided, w.err = true, err
		close(w.done)
	}
	g.setQueue(g.queue[:0])
}

// enqueue puts a waiter for n bytes at the end of the line.
// The caller holds mu.
func (g *guard) enqueue(n int64) *waiter {
	w := &waiter{bytes: n, done: make(chan struct{})}
	g.setQueue(append(g.queue, w))

	return w
}

// dequeue takes a waiter that gave up out of the line, and serves the ones behind it against the room there is.
// The caller holds mu.
func (g *guard) dequeue(w *waiter) {
	kept := g.queue[:0]
	for _, q := range g.queue {
		if q != w {
			kept = append(kept, q)
		}
	}
	g.setQueue(kept)
	g.serveRoom()
}

// setQueue installs the line q and clears the references the old one held beyond it.
func (g *guard) setQueue(q []*waiter) {
	// A shorter line shares the array of the old one; the slots past its end still point at waiters.
	if len(q) < len(g.queue) {
		clear(g.queue[len(q):])
	}
	g.queue = q
	g.queued.Store(int32(len(q))) //nolint:gosec // a line of goroutines is far shorter than 2^31
}

// result is what Reserve returns for a decided waiter.
func (w *waiter) result(g *guard) (Reservation, error) {
	if w.granted {
		return Reservation{g: g, bytes: w.bytes}, nil
	}

	return Reservation{}, w.err
}
