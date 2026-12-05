package oomori

import (
	"fmt"
)

// start runs the sampler and the watchdog until Close.
func (g *Guard) start() {
	sampleTicks, stopSample := g.seams.clock.ticker(g.cfg.interval)
	watchTicks, stopWatch := g.seams.clock.ticker(g.cfg.interval)
	g.done.Go(func() {
		defer stopSample()
		for {
			select {
			case <-g.stop:
				return
			case <-sampleTicks:
			case <-g.request:
			}
			// A tick or a request and the stop can both be ready: no sample begins once the guard is closed.
			if State(g.state.Load()) == StateClosed {
				return
			}
			_ = g.sample()
		}
	})
	g.done.Go(func() {
		defer stopWatch()
		for {
			select {
			case <-g.stop:
				return
			case <-watchTicks:
			}
			g.watch()
		}
	})
	// The loop runs with the guard's own calls off too: Reclaim asks it for a call.
	if g.seams.freeOS != nil {
		g.done.Go(g.freeLoop)
	}
}

// sample takes one sample and publishes it, or records its failure.
// One goroutine calls it at a time: New for the first sample, then the sampler.
//
// Returns:
//   - error: why the sample was not published
func (g *Guard) sample() error {
	g.mu.Lock()
	g.started++
	// The calls to return memory that have ended: this sample begins after each of them.
	calls := g.freeCalls.Load()
	// Every request made so far is satisfied by this sample, which begins after it.
	select {
	case <-g.request:
	default:
	}
	// Pending is taken before the clock is read, so every release it holds came before the sample began;
	// and under mu, so that Stats finds an amount in pending or in flight, and never in both or in neither.
	took := g.takePending()
	g.inFlight.Store(took)
	g.mu.Unlock()

	began := g.seams.clock.now()
	s, err := g.read()
	run(g.seams.hooks.beforePublish)

	g.mu.Lock()
	closed := State(g.state.Load()) == StateClosed
	if !closed && err == nil && g.seams.clock.now().Sub(began) > g.cfg.staleAge {
		err = errTooSlow
	}
	switch {
	case closed:
		g.giveBack(took)
		err = ErrClosed
	case err != nil:
		g.giveBack(took)
		g.lastErr = err
		g.failures++
		g.state.CompareAndSwap(int32(StateHealthy), int32(StateDegraded))
	default:
		// The amount first, then the state: a query that sees healthy sees the new amount.
		// lastSuccess first, so publish knows when this sample began.
		g.lastSuccess = began
		g.publish(s.budget, took)
		g.setLevel(s)
		g.watchRoom(s)
		g.watchOwed()
		g.last, g.lastErr, g.failures = s, nil, 0
		g.covered = calls
		g.state.Store(int32(StateHealthy))
	}
	g.inFlight.Store(0)
	g.ended++
	g.wakeAll()
	g.mu.Unlock()

	if g.seams.levels != nil {
		if err == nil {
			g.seams.levels.Commit()
		} else {
			g.seams.levels.Abort()
		}
	}

	return err
}

// read takes every reading of one sample; a sample is complete only when each of them succeeded.
func (g *Guard) read() (sampled, error) {
	t := terms{bound: g.cfg.bound}
	var visible bool
	var err error
	if g.seams.levels != nil {
		if t.levels, visible, err = g.seams.levels.Read(); err != nil {
			return sampled{}, fmt.Errorf("cgroup: %w", err)
		}
	}
	if t.hostTotal, t.hostAvailable, err = g.seams.host(); err != nil {
		return sampled{}, fmt.Errorf("host: %w", err)
	}
	rt, err := g.seams.runtime()
	if err != nil {
		return sampled{}, fmt.Errorf("go runtime: %w", err)
	}

	return compute(t, visible, rt, g.cfg.parts), nil
}

// watch makes the guard stale when its last successful sample began longer ago than the stale age.
// It reads the clock under the mutex, so a sample published meanwhile is seen.
func (g *Guard) watch() {
	run(g.seams.hooks.beforeWatch)
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := State(g.state.Load()); s != StateHealthy && s != StateDegraded {
		return
	}
	if g.seams.clock.now().Sub(g.lastSuccess) > g.cfg.staleAge {
		g.state.Store(int32(StateStale))
		var err error
		if g.cfg.policy == StaleReject {
			err = ErrStale
		}
		g.drain(err)
		g.wakeAll()
	}
}

// takePending takes everything released so far, when a sample begins.
func (g *Guard) takePending() int64 {
	return g.pending.Swap(0)
}

// giveBack returns to pending what a sample took, when the sample failed or was discarded.
func (g *Guard) giveBack(took int64) {
	g.pending.Add(took)
}
