package oomori

import (
	"errors"
	"fmt"

	"github.com/arloliu/oomori/internal/cgroup"
)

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
	// The loop runs with the guard's own calls off too: Reclaim asks it for a call.
	if g.seams.freeOS != nil {
		g.done.Go(g.freeLoop)
	}
}

// freeLoop returns free memory to the system on each request, then asks the sampler for a fresh sample,
// so the room it gave back is published without waiting for the next tick.
// It runs apart from the sampler, so a long collection does not hold a sample back.
func (g *guard) freeLoop() {
	for {
		select {
		case <-g.stop:
			return
		case <-g.freeReq:
		}
		g.freeOnce()
	}
}

// freeOnce returns free memory to the system, judges the call, records when it ended and how long it took,
// and asks for a fresh sample.
// The call helped when what the runtime holds from the system fell by at least a hundredth of the total during it.
// What the runtime released is no measure: it also rises when the heap grows into memory not yet backed.
// After a call that did not help the gap doubles, up to the ceiling of the configuration.
// A call the net asked for that did not help doubles from at least netAge, which takes the gap to the ceiling at once.
// After a call the guard made on its own, for its estimate of the garbage or for the first waiter in line,
// freeGap doubles as well, helped or not, from callGapFactor times the call or one interval:
// processes held at the margin, whose calls help every time, would else call at the least gap for as long as they are held
// (measured: 12% to 30% of the CPU limit).
// A call that helped does not return freeGap; watchShort does, once the room has not been short for as long as it is.
// Any call the net asked for doubles netGap, from netAge up to maxNetGap, helped or not:
// a call that returns what the process dropped since the call before helps every time,
// and a wait that returned to netAge after each call that helped stayed there
// (measured, with the garbage of the guard's own samples, before a sample allocated a thirteenth of it).
// watchRoom returns netGap to 0 once the room is no longer short.
// A failed read of the runtime leaves the call unjudged: netGap stays, and freeGap grows only as after a call of the guard's own.
// A call that Reclaim asked for is judged like any other, and is not one of the guard's own.
func (g *guard) freeOnce() {
	g.mu.Lock()
	// What is dropped from here on may survive the collection, so a Reclaim from here on is owed another.
	g.freeRunning, g.owed = true, false
	asked := g.freeAsked
	g.freeAsked = false
	g.mu.Unlock()
	before, errBefore := g.readFreeRuntime()
	start := g.seams.clock.now()
	g.seams.freeOS()
	end := g.seams.clock.now()
	after, errAfter := g.readFreeRuntime()
	g.mu.Lock()
	g.freeing, g.freeRunning, g.lastFree, g.lastCall = false, false, end, end.Sub(start)
	g.freeAfter = g.started
	g.freeCalls.Add(1)
	if asked {
		g.lastAsked, g.askedCall = end, end.Sub(start)
	}
	judged := errBefore == nil && errAfter == nil
	helped := judged && cgroup.Sub(before.used(), after.used()) >= g.last.total/100
	if judged && g.freeNet {
		g.netGap = min(2*max(g.netGap, netAge), maxNetGap)
	}
	if helped {
		g.freeHelped.Add(1)
	}
	if judged && !helped {
		base := g.gap()
		if g.freeNet {
			base = max(base, netAge)
		}
		g.freeGap = min(2*base, g.cfg.maxGap)
	} else if !asked && !g.freeNet {
		g.freeGap = min(max(2*g.freeGap, callGapFactor*g.lastCall, g.cfg.interval), g.cfg.maxGap)
	}
	g.mu.Unlock()
	select {
	case g.request <- struct{}{}:
	default:
	}
}

// readFreeRuntime reads the Go runtime for freeOnce, through a reader of its own.
func (g *guard) readFreeRuntime() (goRuntime, error) {
	if g.seams.freeRuntime == nil {
		return goRuntime{}, errors.New("no reader of the Go runtime")
	}

	return g.seams.freeRuntime()
}

// sample takes one sample and publishes it, or records its failure.
// One goroutine calls it at a time: New for the first sample, then the sampler.
//
// Returns:
//   - error: why the sample was not published
func (g *guard) sample() error {
	g.mu.Lock()
	g.started++
	number := g.started
	// Every request made so far is satisfied by this sample, which begins after it.
	select {
	case <-g.request:
	default:
	}
	g.mu.Unlock()

	// Pending is taken before the clock is read, so every release it holds came before the sample began.
	took := g.takePending()
	g.inFlight.Store(took)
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
		g.published = number
		g.state.Store(int32(StateHealthy))
	}
	g.inFlight.Store(0)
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
		var err error
		if g.cfg.policy == StaleReject {
			err = ErrStale
		}
		g.drain(err)
		g.wakeAll()
	}
}

// takePending takes everything released so far, when a sample begins.
func (g *guard) takePending() int64 {
	return g.pending.Swap(0)
}

// giveBack returns to pending what a sample took, when the sample failed or was discarded.
func (g *guard) giveBack(took int64) {
	g.pending.Add(took)
}
