package oomori

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ceilingGuard is a stuck guard whose calls give back a hundredth of the total, under a ceiling of 30 s for ownGap.
func ceilingGuard(t *testing.T) stuck {
	t.Helper()
	s := stuckGuard(t)
	s.g.mu.Lock()
	s.g.cfg.ownCeil = 30 * time.Second
	s.g.mu.Unlock()
	giveBack(s.h, s.g, 1)
	require.NoError(t, s.g.sample())
	require.NoError(t, s.g.sample())

	return s
}

func TestOwnGapDoublesAfterCallsThatHelped(t *testing.T) {
	t.Parallel()
	s := ceilingGuard(t)
	h, g := s.h, s.g

	// Each call helps, so freeGap stays 0, and the head still waits: the gap doubles from one interval.
	for _, ms := range []int{100, 200, 400, 800} {
		call(t, h, g, 0)
		gapAfterCall(t, h, g, time.Duration(ms)*time.Millisecond)
		g.mu.Lock()
		assert.Zero(t, g.freeGap)
		g.mu.Unlock()
	}
	assert.True(t, requested(g))
}

func TestOwnGapStartsAtTwentyTimesTheCallAndStopsAtTheCeiling(t *testing.T) {
	t.Parallel()
	s := ceilingGuard(t)
	h, g := s.h, s.g

	require.True(t, requested(g))
	h.clock.advance(50 * time.Millisecond)
	g.seams.freeOS = func() { h.clock.advance(50 * time.Millisecond) }
	g.freeOnce()
	g.mu.Lock()
	assert.Equal(t, time.Second, g.ownGap, "20 times a call of 50 ms")
	g.ownGap = 25 * time.Second
	g.mu.Unlock()

	gapAfterCall(t, h, g, 25*time.Second)
	g.seams.freeOS = func() {}
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 30*time.Second)
	assert.True(t, requested(g))
}

func TestOwnGapReturnsOnceNoSampleWasShortForAsLongAsItIs(t *testing.T) {
	t.Parallel()
	s := ceilingGuard(t)
	h, g := s.h, s.g
	call(t, h, g, 0)
	g.mu.Lock()
	g.ownGap = 10 * time.Second
	g.mu.Unlock()

	// The holder releases, the waiter is admitted, and no sample is short from here on.
	s.r.Release()
	require.NoError(t, g.sample())
	s.w.wait(t)
	h.clock.advance(10*time.Second - time.Millisecond)
	require.NoError(t, g.sample())
	g.mu.Lock()
	assert.Equal(t, 10*time.Second, g.ownGap, "not short for less than the gap")
	g.mu.Unlock()

	// A sample that is short again starts the time over.
	w := lineUp(t, t.Context(), g, 100)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	s.w.r.Release()
	require.NoError(t, g.sample())
	w.wait(t)
	h.clock.advance(10*time.Second - time.Millisecond)
	require.NoError(t, g.sample())
	g.mu.Lock()
	assert.Equal(t, 10*time.Second, g.ownGap, "short once in between")
	g.mu.Unlock()

	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	g.mu.Lock()
	assert.Zero(t, g.ownGap)
	g.mu.Unlock()
}

func TestOwnGapLeftByACallOfReclaimAndOfTheNet(t *testing.T) {
	t.Parallel()
	s := ceilingGuard(t)
	h, g := s.h, s.g
	call(t, h, g, 0)
	g.mu.Lock()
	require.Equal(t, 100*time.Millisecond, g.ownGap)

	// A call that a Reclaim waits for, and one the net asked for, do not double it.
	g.freeing, g.freeAsked = true, true
	g.mu.Unlock()
	g.freeOnce()
	g.mu.Lock()
	assert.Equal(t, 100*time.Millisecond, g.ownGap)
	g.freeing, g.freeNet = true, true
	g.mu.Unlock()
	g.freeOnce()
	g.mu.Lock()
	assert.Equal(t, 100*time.Millisecond, g.ownGap)

	// The net is not held by it: with ownGap at its ceiling it asks once the gap of today has passed.
	g.ownGap = 30 * time.Second
	g.freeGap = 0
	g.mu.Unlock()
	h.clock.advance(time.Second)
	g.mu.Lock()
	g.askFree(false)
	assert.False(t, g.freeing, "the guard's own call waits for ownGap")
	g.askFree(true)
	assert.True(t, g.freeing, "the net does not")
	g.mu.Unlock()
}

func TestOwnGapStaysZeroWithoutACeiling(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	giveBack(h, g, 1)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	for range 3 {
		call(t, h, g, 0)
		gapAfterCall(t, h, g, 100*time.Millisecond)
	}
	g.mu.Lock()
	assert.Zero(t, g.ownGap)
	g.mu.Unlock()
}

func TestOwnGapCeilingFromTheEnvironment(t *testing.T) {
	t.Setenv(ownGapEnv, "45s")
	c, err := configure("", nil)
	require.NoError(t, err)
	assert.Equal(t, 45*time.Second, c.ownCeil)

	t.Setenv(ownGapEnv, "soon")
	_, err = configure("", nil)
	require.Error(t, err)
}
