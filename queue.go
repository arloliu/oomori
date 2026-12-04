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

// maxFreeGap is the most the time between two calls to return memory grows to.
// It is netAge and no more: memory dropped while the calls did not help is found again within it,
// once a collection has shown it.
const maxFreeGap = netAge

// maxNetGap is the most the net waits after calls of its own while the room stays short.
// It is the time after which the Go runtime collects by itself when nothing else has (read: forcegcperiod, 2 minutes),
// so past it the net adds a collection only where the runtime makes none, which is with GOGC off.
const maxNetGap = 2 * time.Minute

// watchHead counts the publishes the first waiter in line has waited through,
// and asks for free memory to be returned to the system once it has waited two.
// The caller holds mu.
func (g *guard) watchHead() {
	if len(g.queue) == 0 {
		g.head, g.headWaits = nil, 0

		return
	}
	if g.queue[0] != g.head {
		g.head, g.headWaits = g.queue[0], 0
	}
	g.headWaits++
	if g.headWaits >= 2 {
		g.askFree(false)
	}
}

// netAge is how long no collection may complete before the room short of every heap object and the free heap
// is reason enough to return memory, though the estimate of the garbage be small.
const netAge = 30 * time.Second

// watchRoom asks for free memory to be returned to the system when the available amount is less than
// what a call could give back, and that is at least a hundredth of the total:
// less than the estimate of the garbage;
// or, once no collection has completed for netWait, less than every heap object and the free heap.
// The caller holds mu.
func (g *guard) watchRoom(s sampled) {
	now := g.seams.clock.now()
	if s.cycles != g.cycles || g.cycleAt.IsZero() {
		g.cycles, g.cycleAt = s.cycles, now
		// Drawn once for each collection seen: drawn at each sample, the earliest draw would win.
		g.netShare = 0
		if g.seams.jitter != nil {
			g.netShare = g.seams.jitter()
		}
	}
	room := g.available.Load()
	short := func(n uint64) bool {
		return n >= s.total/100 && room < int64(min(n, cgroup.MaxBytes)) //nolint:gosec // at most 2^60
	}
	g.watchShort(now, short(s.garbage))
	if short(s.garbage) {
		g.askFree(false)
	} else if !short(s.reclaimable) {
		// The net backs off for as long as the room stays short, and starts from netAge the next time it is.
		g.netGap = 0
	} else if now.Sub(g.cycleAt) >= g.netWait() {
		g.askFree(true)
	}
}

// netWait is how long no collection may complete before the net asks for a call:
// netAge, or netGap or the gap when longer, and up to half as much again by the share drawn for this collection,
// so that processes whose collections fell together do not call together.
// The caller holds mu.
func (g *guard) netWait() time.Duration {
	wait := max(netAge, g.netGap, g.gap())

	return wait + time.Duration(g.netShare*float64(wait/2))
}

// askFree asks for free memory to be returned to the system,
// unless the calls are off, one runs, or the last ended less than the gap ago.
// net says the net of watchRoom alone asks, with no estimate of garbage behind it.
// The caller holds mu.
func (g *guard) askFree(net bool) {
	if !g.cfg.freeOS || g.freeing {
		return
	}
	gap := g.gap()
	// The net is not under ownGap: it is what finds memory dropped where nothing else looks.
	if !net {
		gap = max(gap, g.ownGap)
	}
	if !g.lastFree.IsZero() && g.seams.clock.now().Sub(g.lastFree) < gap {
		return
	}
	g.startFree(net)
}

// ownGapEnv names the environment variable that holds the ceiling of ownGap, as a duration. Experiment of plan 017.
const ownGapEnv = "OOMORI_EXP_OWN_GAP"

// watchShort records a sample that is short, of the estimate of the garbage as garbage says or with a waiter two publishes in line,
// and returns ownGap to 0 once no sample has been short for as long as ownGap is.
// One sample that is not short does not return it: after a call that helped the estimate is next to nothing.
// The caller holds mu.
func (g *guard) watchShort(now time.Time, garbage bool) {
	if garbage || g.headWaits >= 2 {
		g.lastShort = now
	} else if now.Sub(g.lastShort) >= g.ownGap {
		g.ownGap = 0
	}
}

// growOwnGap doubles ownGap after a call the guard made on its own, from the gap that follows a call today,
// up to cfg.ownCeil. The caller holds mu.
func (g *guard) growOwnGap() {
	if g.cfg.ownCeil > 0 {
		g.ownGap = min(max(2*g.ownGap, callGapFactor*g.lastCall, g.cfg.interval), g.cfg.ownCeil)
	}
}

// startFree asks freeLoop for one call; the caller holds mu and has seen that none is asked for.
func (g *guard) startFree(net bool) {
	g.freeing, g.freeNet = true, net
	// freeing keeps the channel empty until the call ends, so this never blocks.
	g.freeReq <- struct{}{}
}

// callGapFactor is how many times the last call's own duration the gap is at least,
// so that the calls a guard makes on its own fill at most about a twentieth of the wall time however long each takes,
// and the calls that Reclaim asks for another twentieth.
// It spaces the calls; it does not bound the processor time of several guards together.
const callGapFactor = 20

// gap is the least time from the end of one call to return memory to the start of the next:
// one interval, or freeGap when longer, and at least callGapFactor times the last call.
// The caller holds mu.
func (g *guard) gap() time.Duration {
	return max(g.cfg.interval, g.freeGap, callGapFactor*g.lastCall)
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
