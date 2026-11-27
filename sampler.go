package oomori

import "fmt"

// start runs the sampler and the watchdog until Close.
func (g *guard) start() {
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
}

// sample takes one sample and publishes it, or records its failure.
// One goroutine calls it at a time: New for the first sample, then the sampler.
//
// Returns:
//   - error: why the sample was not published
func (g *guard) sample() error {
	g.mu.Lock()
	g.started++
	// Every request made so far is satisfied by this sample, which begins after it.
	select {
	case <-g.request:
	default:
	}
	g.mu.Unlock()

	began := g.seams.clock.now()
	took := g.takePending()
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
		g.publish(s.budget, took)
		g.last, g.lastSuccess, g.lastErr, g.failures = s, began, nil, 0
		g.state.Store(int32(StateHealthy))
	}
	g.ended++
	g.wakeAll()
	g.mu.Unlock()

	if g.seams.levels != nil {
		if err == nil {
			g.seams.levels.commit()
		} else {
			g.seams.levels.abort()
		}
	}

	return err
}

// read takes every reading of one sample; a sample is complete only when each of them succeeded.
func (g *guard) read() (sampled, error) {
	t := terms{bound: g.cfg.bound}
	var visible bool
	var err error
	if g.seams.levels != nil {
		if t.levels, visible, err = g.seams.levels.read(); err != nil {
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
func (g *guard) watch() {
	run(g.seams.hooks.beforeWatch)
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := State(g.state.Load()); s != StateHealthy && s != StateDegraded {
		return
	}
	if g.seams.clock.now().Sub(g.lastSuccess) > g.cfg.staleAge {
		g.state.Store(int32(StateStale))
		g.wakeAll()
	}
}

// takePending takes everything released so far, when a sample begins.
func (g *guard) takePending() int64 {
	return g.pending.Swap(0)
}

// publish applies a successful sample: the available amount gets, in one step,
// the change in budget plus what the sample took from pending.
func (g *guard) publish(budget, took int64) {
	g.available.Add(budget - g.budget.Load() + took)
	g.budget.Store(budget)
}

// giveBack returns to pending what a sample took, when the sample failed or was discarded.
func (g *guard) giveBack(took int64) {
	g.pending.Add(took)
}
