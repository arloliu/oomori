package oomori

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
func (g *Guard) publish(budget, took int64) {
	delta := budget - g.budget.Load() + took
	// share is what of delta the line may take before any other caller sees it.
	// A negative amount does not change until this publish, since no reservation succeeds against it,
	// so the share is what is left of delta once that is paid.
	// A fall is applied at once: there is nothing new to hand out, and the line is served from what is left.
	var share int64
	if delta > 0 {
		share = max(delta+min(g.available.Load(), 0), 0)
	} else {
		g.available.Add(delta)
	}
	left := share
	g.serve(budget, func(n int64) bool {
		// From the share first. What the share does not cover comes out of the room that was there,
		// in one compare-and-swap, while the share is still out of every other caller's sight:
		// a waiter that needs both parts cannot lose the second to a TryReserve.
		short := max(n-left, 0)
		if short > 0 {
			if _, ok := g.reserveRoom(short); !ok {
				return false
			}
		}
		left -= n - short

		return true
	})
	if delta > 0 {
		g.available.Add(delta - (share - left))
	}
	g.budget.Store(budget)
	g.watchHead()
}

// serveRoom grants the waiters in order against the available amount, each by one compare-and-swap.
// The caller holds mu.
func (g *Guard) serveRoom() {
	g.serve(g.budget.Load(), func(n int64) bool {
		_, ok := g.reserveRoom(n)

		return ok
	})
}

// serve grants the waiters in order while take admits them, and stops at the first one that take refuses.
// A waiter asking for more than the whole budget is passed over and keeps its place.
// The caller holds mu.
func (g *Guard) serve(budget int64, take func(int64) bool) {
	if len(g.queue) == 0 {
		return
	}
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
		w.decided, w.granted = true, true
		close(w.done)
	}
	g.setQueue(kept)
}

// drain decides every waiter with err, on a change to stale or closed.
// The caller holds mu.
func (g *Guard) drain(err error) {
	for _, w := range g.queue {
		w.decided, w.err = true, err
		close(w.done)
	}
	g.setQueue(g.queue[:0])
}

// enqueue puts a waiter for n bytes at the end of the line.
// The caller holds mu.
func (g *Guard) enqueue(n int64) *waiter {
	w := &waiter{bytes: n, done: make(chan struct{})}
	g.setQueue(append(g.queue, w))

	return w
}

// dequeue takes a waiter that gave up out of the line, and serves the ones behind it against the room there is.
// The caller holds mu.
func (g *Guard) dequeue(w *waiter) {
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
func (g *Guard) setQueue(q []*waiter) {
	// A shorter line shares the array of the old one; the slots past its end still point at waiters.
	if len(q) < len(g.queue) {
		clear(g.queue[len(q):])
	}
	g.queue = q
	g.queued.Store(int32(len(q))) //nolint:gosec // a line of goroutines is far shorter than 2^31
}

// result is what Reserve returns for a decided waiter.
func (w *waiter) result(g *Guard) (Reservation, error) {
	if w.granted {
		return Reservation{g: g, bytes: w.bytes}, nil
	}

	return Reservation{}, w.err
}
