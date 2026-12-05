package oomori

import (
	"context"
	"time"
)

// Reclaimed is what Reclaim reports.
type Reclaimed struct {
	// Available is the available amount in bytes when the call returned; it can be negative.
	Available int64
	// Collected is true when a collection that began after the call was made has ended,
	// and a sample taken after it was published.
	Collected bool
	// RetryAfter is how long to wait before a call can collect again.
	RetryAfter time.Duration
}

// Reclaim asks the guard to collect and to return free memory to the system, once the caller has dropped what it sheds.
//
// The collection runs on the guard's goroutine, never on the caller's,
// and the call returns once a sample taken after the collection is published.
// Callers that ask before the collection begins share it.
// The guard collects no sooner than one interval after its last collection ended,
// nor than 20 times as long as the last collection a Reclaim waited for took.
// A collection the guard made on its own holds this call back for one interval and no longer.
// A call inside that time, or while a collection runs, does not collect:
// it returns at once with Collected false and the time to wait,
// and the guard collects once on its own when the time is over.
// An object dropped after a collection began can survive it, so drop first and call after.
// WithoutFreeOSMemory does not stop this call.
// It is not a query: it waits, and it makes the runtime collect.
//
// Returns:
//   - Reclaimed: the room there is, whether the guard collected, and when to ask again
//   - error: ErrClosed, ErrStale whatever the stale policy, or the context's error
func (g *Guard) Reclaim(ctx context.Context) (Reclaimed, error) {
	if err := g.reclaimable(); err != nil {
		return Reclaimed{}, err
	}
	if err := ctx.Err(); err != nil {
		return Reclaimed{}, err
	}
	// Without a platform nothing is sampled, and without the call nothing can be collected.
	if State(g.state.Load()) == StateUnsupported || g.seams.freeOS == nil {
		return Reclaimed{Available: g.available.Load()}, nil
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.reclaimable(); err != nil {
		return Reclaimed{}, err
	}
	// A collection that runs began before this call, so what the caller dropped may survive it;
	// when it will end is not known, so the time to wait is the gap that follows a call.
	if g.freeRunning {
		g.owed = true

		return Reclaimed{Available: g.available.Load(), RetryAfter: g.leastGap()}, nil
	}
	if wait := g.untilFree(); !g.freeing && wait > 0 {
		g.owed = true

		return Reclaimed{Available: g.available.Load(), RetryAfter: wait}, nil
	}
	if !g.freeing {
		g.startFree(false)
	}
	g.freeAsked = true
	if err := g.waitCollected(ctx, g.freeCalls.Load()+1); err != nil {
		return Reclaimed{}, err
	}

	return Reclaimed{Available: g.available.Load(), Collected: true, RetryAfter: g.untilFree()}, nil
}

// reclaimable returns the error of a guard that cannot reclaim: closed, or stale under either policy.
func (g *Guard) reclaimable() error {
	switch State(g.state.Load()) {
	case StateClosed:
		return ErrClosed
	case StateStale:
		return ErrStale
	case StateHealthy, StateDegraded, StateUnsupported:
		return nil
	}

	return nil
}

// waitCollected waits until the call numbered want has ended and a sample that began after it is published,
// the guard becomes stale or closed, or ctx is done.
// A later call that ends while that sample runs does not make the caller wait for another.
// The caller holds mu.
func (g *Guard) waitCollected(ctx context.Context, want uint64) error {
	for g.covered < want {
		if err := g.reclaimable(); err != nil {
			return err
		}
		wake := g.wake
		g.mu.Unlock()
		select {
		case <-wake:
			g.mu.Lock()
		case <-ctx.Done():
			g.mu.Lock()

			return ctx.Err()
		}
	}

	return nil
}

// leastGap is the least time from the end of a call that Reclaim waited for to the next that is asked for:
// one interval, and at least callGapFactor times that call.
// The longer gap after calls that did not help spaces the guard's own calls only.
// The caller holds mu.
func (g *Guard) leastGap() time.Duration {
	return max(g.cfg.interval, callGapFactor*g.askedCall)
}

// untilFree is how long until a call that is asked for can begin, and 0 when it can:
// one interval after the last call ended, whoever asked for it, and leastGap after the last that Reclaim waited for.
// A call the guard made on its own does not hold Reclaim back for longer: what the caller dropped may be newer than it.
// The caller holds mu.
func (g *Guard) untilFree() time.Duration {
	now := g.seams.clock.now()
	var wait time.Duration
	if !g.lastFree.IsZero() {
		wait = g.cfg.interval - now.Sub(g.lastFree)
	}
	if !g.lastAsked.IsZero() {
		wait = max(wait, g.leastGap()-now.Sub(g.lastAsked))
	}

	return max(wait, 0)
}

// watchOwed makes the call a Reclaim was refused, once leastGap has passed and no call is asked for.
// The caller holds mu.
func (g *Guard) watchOwed() {
	if g.owed && !g.freeing && g.seams.freeOS != nil && g.untilFree() == 0 {
		g.startFree(false)
		g.freeAsked = true
	}
}
