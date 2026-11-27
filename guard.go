package oomori

import "sync/atomic"

// guard holds the accounts that the query path reads and the sampler changes.
//
// The available amount is the budget minus what is held.
// A reservation subtracts from it at once;
// a release goes to pending, and only a published sample that took it gives it back.
// So an amount stays held from its reservation until a sample that began after its release is published.
type guard struct {
	// available is the budget minus what is held, and can be negative.
	available atomic.Int64
	// pending is what was released and not yet taken by a sample.
	pending atomic.Int64
	// budget is the budget of the last published sample.
	// Only the sampler writes it.
	budget atomic.Int64
}

// reservation is an amount taken from the available amount.
// Its zero value releases nothing.
// It holds no atomic field: it has one owner at a time, and releasing two copies is a caller's error.
type reservation struct {
	g     *guard
	bytes int64
}

// tryReserve subtracts n from the available amount when n fits, in one compare-and-swap.
// It loads no clock and makes no system call or allocation.
// The caller passes n > 0; the checks of size and state are made before it.
func (g *guard) tryReserve(n int64) (reservation, bool) {
	for {
		fits, swapped := g.reserveAgainst(g.available.Load(), n)
		if !fits {
			return reservation{}, false
		}
		if swapped {
			return reservation{g: g, bytes: n}, true
		}
	}
}

// reserveAgainst makes one attempt of tryReserve against the available amount seen.
// The swap loses when the amount changed since it was seen, and the caller then loads it again.
func (g *guard) reserveAgainst(seen, n int64) (fits, swapped bool) {
	if seen < n {
		return false, false
	}

	return true, g.available.CompareAndSwap(seen, seen-n)
}

// takePending takes everything released so far, when a sample begins.
func (g *guard) takePending() int64 {
	return g.pending.Swap(0)
}

// publish applies a successful sample: the available amount gets, in one step,
// the change in budget plus what the sample took from pending.
// Only the sampler calls it.
func (g *guard) publish(budget, took int64) {
	g.available.Add(budget - g.budget.Load() + took)
	g.budget.Store(budget)
}

// giveBack returns to pending what a sample took, when the sample failed or was discarded.
func (g *guard) giveBack(took int64) {
	g.pending.Add(took)
}

// release hands the amount to pending, for a later sample to give back.
// A second call does nothing.
func (r *reservation) release() {
	if r.bytes == 0 {
		return
	}
	r.g.pending.Add(r.bytes)
	r.g, r.bytes = nil, 0
}
