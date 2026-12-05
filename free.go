package oomori

import (
	"errors"
	"time"

	"github.com/arloliu/oomori/internal/cgroup"
)

// maxFreeGap is the most the time between two calls to return memory grows to, unless WithMaxFreeGap sets less.
// It is netAge and no more: memory dropped while the gap stands there is found again within it,
// once a collection has shown it.
const maxFreeGap = netAge

// maxNetGap is the most the net waits after calls of its own while the room stays short.
// It is the time after which the Go runtime collects by itself when nothing else has (read: forcegcperiod, 2 minutes),
// so past it the net adds a collection only where the runtime makes none, which is with GOGC off.
const maxNetGap = 2 * time.Minute

// netAge is how long no collection may complete before the room short of every heap object and the free heap
// is reason enough to return memory, though the estimate of the garbage be small.
const netAge = 30 * time.Second

// callGapFactor is how many times the last call's own duration the gap is at least,
// so that the calls a guard makes on its own fill at most about a twentieth of the wall time however long each takes,
// and the calls that Reclaim asks for another twentieth.
// It spaces the calls; it does not bound the processor time of several guards together.
const callGapFactor = 20

// hundredth is a hundredth of total, the least amount that counts as garbage worth a call or as a call that helped.
// It is at least one byte: under a bound of less than 100 bytes it would else be nothing, and every call would have helped.
func hundredth(total uint64) uint64 {
	return max(total/100, 1)
}

// freeLoop returns free memory to the system on each request, then asks the sampler for a fresh sample,
// so the room it gave back is published without waiting for the next tick.
// It runs apart from the sampler, so a long collection does not hold a sample back.
func (g *Guard) freeLoop() {
	for {
		select {
		case <-g.stop:
			return
		case <-g.freeReq:
		}
		// A request and the stop can both be ready: no collection begins once the guard is closed.
		if State(g.state.Load()) == StateClosed {
			return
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
func (g *Guard) freeOnce() {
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
	g.freeCalls.Add(1)
	if asked {
		g.lastAsked, g.askedCall = end, end.Sub(start)
	}
	judged := errBefore == nil && errAfter == nil
	helped := judged && cgroup.Sub(before.used(), after.used()) >= hundredth(g.last.total)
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
func (g *Guard) readFreeRuntime() (goRuntime, error) {
	if g.seams.freeRuntime == nil {
		return goRuntime{}, errors.New("no reader of the Go runtime")
	}

	return g.seams.freeRuntime()
}

// watchHead counts the publishes the first waiter in line has waited through,
// and asks for free memory to be returned to the system once it has waited two.
// The caller holds mu.
func (g *Guard) watchHead() {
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

// watchRoom asks for free memory to be returned to the system when the available amount is less than
// what a call could give back, and that is at least a hundredth of the total:
// less than the estimate of the garbage;
// or, once no collection has completed for netWait, less than every heap object and the free heap.
// The caller holds mu.
func (g *Guard) watchRoom(s sampled) {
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
		return n >= hundredth(s.total) && room < int64(min(n, cgroup.MaxBytes)) //nolint:gosec // at most 2^60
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

// watchShort records a sample that is short, of the estimate of the garbage as garbage says
// or with a waiter two publishes in line,
// and returns freeGap to 0 once there has been no such sample and no call for as long as freeGap is.
// One sample that is not short does not return it: after a call that helped the estimate is next to nothing.
// The caller holds mu.
func (g *Guard) watchShort(now time.Time, garbage bool) {
	if garbage || g.headWaits >= 2 {
		g.lastShort = now
	} else if now.Sub(g.lastShort) >= g.freeGap && now.Sub(g.lastFree) >= g.freeGap {
		g.freeGap = 0
	}
}

// netWait is how long no collection may complete before the net asks for a call:
// netAge, or netGap or the gap when longer, and up to half as much again by the share drawn for this collection,
// so that processes whose collections fell together do not call together.
// The caller holds mu.
func (g *Guard) netWait() time.Duration {
	wait := max(netAge, g.netGap, g.gap())

	return wait + time.Duration(g.netShare*float64(wait/2))
}

// askFree asks for free memory to be returned to the system,
// unless the calls are off, one runs, or the last ended less than the gap ago.
// net says the net of watchRoom alone asks, with no estimate of garbage behind it.
// The caller holds mu.
func (g *Guard) askFree(net bool) {
	if !g.cfg.freeOS || g.freeing {
		return
	}
	if !g.lastFree.IsZero() && g.seams.clock.now().Sub(g.lastFree) < g.gap() {
		return
	}
	g.startFree(net)
}

// startFree asks freeLoop for one call; the caller holds mu and has seen that none is asked for.
func (g *Guard) startFree(net bool) {
	g.freeing, g.freeNet = true, net
	// freeing keeps the channel empty until the call ends, so this never blocks.
	g.freeReq <- struct{}{}
}

// gap is the least time from the end of one call to return memory to the start of the next:
// one interval, or freeGap when longer, and at least callGapFactor times the last call.
// The caller holds mu.
func (g *Guard) gap() time.Duration {
	return max(g.cfg.interval, g.freeGap, callGapFactor*g.lastCall)
}
