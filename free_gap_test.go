package oomori

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// helpedGuard is a stuck guard whose calls give back a hundredth of the total, with the head two publishes in line.
func helpedGuard(t *testing.T, opts ...Option) stuck {
	t.Helper()
	s := stuckGuard(t, opts...)
	giveBack(s.h, s.g, 1)
	require.NoError(t, s.g.sample())
	require.NoError(t, s.g.sample())

	return s
}

// netGuard is a guard short of room over a heap that was all live at the last collection: only the net asks.
func netGuard(t *testing.T) (*harness, *Guard) {
	t.Helper()
	h := newHarness(1000)
	h.reads.set(func(f *fakeReads) {
		f.available = 50
		f.rt.objects, f.rt.live, f.rt.cycles, f.rt.total = 100, 100, 3, 1000
	})
	g := h.guard(t, WithInterval(100*time.Millisecond))
	g.seams.freeOS = func() {}
	require.False(t, requested(g))

	return h, g
}

func freeGap(g *Guard) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.freeGap
}

func TestFreeGapDoublesAfterCallsThatHelped(t *testing.T) {
	t.Parallel()
	s := helpedGuard(t)
	h, g := s.h, s.g

	// Each call helps and the head still waits: the gap doubles from one interval.
	for _, ms := range []int{100, 200, 400, 800} {
		call(t, h, g, 0)
		gapAfterCall(t, h, g, time.Duration(ms)*time.Millisecond)
	}
	assert.True(t, requested(g))
	assert.Equal(t, uint64(4), g.Stats().FreeCallsHelped)
}

func TestFreeGapStartsAtTwentyTimesTheCallAndStopsAtTheCeiling(t *testing.T) {
	t.Parallel()
	s := helpedGuard(t)
	h, g := s.h, s.g

	require.True(t, requested(g))
	g.seams.freeOS = func() {
		h.clock.advance(50 * time.Millisecond)
		h.reads.set(func(f *fakeReads) { f.rt.released++ })
	}
	g.freeOnce()
	assert.Equal(t, time.Second, freeGap(g), "20 times a call of 50 ms")

	g.mu.Lock()
	g.freeGap = 25 * time.Second
	g.mu.Unlock()
	gapAfterCall(t, h, g, 25*time.Second)
	giveBack(h, g, 1)
	call(t, h, g, 0)
	gapAfterCall(t, h, g, maxFreeGap)
	assert.True(t, requested(g))
}

func TestWithMaxFreeGap(t *testing.T) {
	t.Parallel()
	s := helpedGuard(t, WithMaxFreeGap(300*time.Millisecond))
	h, g := s.h, s.g

	for _, ms := range []int{100, 200, 300, 300} {
		call(t, h, g, 0)
		gapAfterCall(t, h, g, time.Duration(ms)*time.Millisecond)
	}

	// A call that does not help stops at the same ceiling.
	g.seams.freeOS = func() {}
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 300*time.Millisecond)
	assert.True(t, requested(g))

	for _, d := range []time.Duration{0, -time.Second, maxFreeGap + 1} {
		_, err := configure("", []Option{WithMaxFreeGap(d)})
		require.ErrorIs(t, err, ErrInvalidConfig, "%v", d)
	}
	c, err := configure("", []Option{WithMaxFreeGap(maxFreeGap)})
	require.NoError(t, err)
	assert.Equal(t, maxFreeGap, c.maxGap)
}

func TestFreeGapReturnsOnceNothingWasShortForAsLongAsItIs(t *testing.T) {
	t.Parallel()
	s := helpedGuard(t)
	h, g := s.h, s.g
	call(t, h, g, 0)
	g.mu.Lock()
	g.freeGap = 10 * time.Second
	g.mu.Unlock()

	// The holder releases, the waiter is admitted, and no sample is short from here on.
	s.r.Release()
	require.NoError(t, g.sample())
	s.w.wait(t)
	h.clock.advance(10*time.Second - time.Millisecond)
	require.NoError(t, g.sample())
	assert.Equal(t, 10*time.Second, freeGap(g), "not short for less than the gap")

	// A sample that is short again starts the time over.
	w := lineUp(t, t.Context(), g, 100)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	s.w.r.Release()
	require.NoError(t, g.sample())
	w.wait(t)
	h.clock.advance(10*time.Second - time.Millisecond)
	require.NoError(t, g.sample())
	assert.Equal(t, 10*time.Second, freeGap(g), "short once in between")

	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	assert.Zero(t, freeGap(g))
}

func TestFreeGapIsNotReturnedBeforeItHasPassedSinceTheLastCall(t *testing.T) {
	t.Parallel()
	h, g := netGuard(t)

	// Nothing was short of the garbage for a long time, and the net's call does not help: the gap is the ceiling at once,
	// and the samples that follow, none of them short, leave it there until it has passed.
	h.clock.advance(netAge)
	require.NoError(t, g.sample())
	call(t, h, g, 0)
	require.NoError(t, g.sample())
	assert.Equal(t, maxFreeGap, freeGap(g))
	h.clock.advance(maxFreeGap - time.Millisecond)
	require.NoError(t, g.sample())
	assert.Equal(t, maxFreeGap, freeGap(g))
	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	assert.Zero(t, freeGap(g))
}

func TestFreeGapLeftByACallOfReclaimOrOfTheNetThatHelped(t *testing.T) {
	t.Parallel()
	s := helpedGuard(t)
	h, g := s.h, s.g
	call(t, h, g, 0)
	require.Equal(t, 100*time.Millisecond, freeGap(g))

	// A call that a Reclaim waits for, and one the net asked for, neither double it nor return it.
	g.mu.Lock()
	g.freeing, g.freeAsked = true, true
	g.mu.Unlock()
	g.freeOnce()
	assert.Equal(t, 100*time.Millisecond, freeGap(g))
	g.mu.Lock()
	g.freeing, g.freeNet = true, true
	g.mu.Unlock()
	g.freeOnce()
	assert.Equal(t, 100*time.Millisecond, freeGap(g))
	assert.Equal(t, uint64(3), g.Stats().FreeCallsHelped)
}

func TestNetAsksOnceItsWaitHasPassedWithTheGapAtItsCeiling(t *testing.T) {
	t.Parallel()
	h, g := netGuard(t)
	g.mu.Lock()
	// A call of the guard's own has just ended with the gap at its ceiling; the call was a collection.
	g.freeGap, g.lastFree = maxFreeGap, h.clock.now()
	g.mu.Unlock()
	h.reads.set(func(f *fakeReads) { f.rt.cycles++ })
	require.NoError(t, g.sample())

	h.clock.advance(netAge - time.Millisecond)
	require.NoError(t, g.sample())
	assert.False(t, requested(g))
	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	assert.True(t, requested(g), "the net asks netAge after the collection, as with no gap")
}
