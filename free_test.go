package oomori

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stuckGuard is a guard whose whole budget of 100 is held, with a Reserve of 50 waiting in line.
func stuckGuard(t *testing.T, opts ...Option) (*harness, *guard, *pendingReserve) {
	t.Helper()
	h := newHarness(100)
	g := h.guard(t, append([]Option{WithInterval(100 * time.Millisecond)}, opts...)...)
	reserve(t, g, 100)

	return h, g, lineUp(t, t.Context(), g, 50)
}

func TestFreeOSMemoryOffByDefault(t *testing.T) {
	t.Parallel()
	_, g, w := stuckGuard(t)
	for range 3 {
		require.NoError(t, g.sample())
	}
	assert.Empty(t, g.freeReq)
	assert.False(t, w.finished())
}

func TestFreeOSMemoryOnceTheHeadWaitedTwoSamples(t *testing.T) {
	t.Parallel()
	h, g, _ := stuckGuard(t, WithFreeOSMemory())

	require.NoError(t, g.sample())
	assert.Empty(t, g.freeReq, "one sample waited through")
	require.NoError(t, g.sample())
	require.Len(t, g.freeReq, 1, "two samples waited through")
	<-g.freeReq

	for range 3 {
		require.NoError(t, g.sample())
	}
	assert.Empty(t, g.freeReq, "at most once per stale age")

	h.clock.advance(time.Second)
	require.NoError(t, g.sample())
	assert.Len(t, g.freeReq, 1, "the head still waits once the stale age has passed")
}

func TestFreeOSMemoryCountRestartsWithANewHead(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t, WithInterval(100*time.Millisecond), WithFreeOSMemory())
	reserve(t, g, 100)
	ctx, cancel := context.WithCancel(t.Context())
	head := lineUp(t, ctx, g, 60)
	lineUp(t, t.Context(), g, 50)

	require.NoError(t, g.sample())
	cancel()
	head.wait(t)
	require.NoError(t, g.sample())
	assert.Empty(t, g.freeReq, "the new head has waited through one sample")
	require.NoError(t, g.sample())
	assert.Len(t, g.freeReq, 1)
}

func TestFreeOSMemoryRunsApartFromTheSampler(t *testing.T) {
	t.Parallel()
	h, g, w := stuckGuard(t, WithFreeOSMemory())
	entered, release := make(chan struct{}, 4), make(chan struct{})
	g.seams.freeOS = func() {
		entered <- struct{}{}
		<-release
	}
	g.done.Go(g.freeLoop)

	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	<-entered
	// The call is held; samples still publish, and a request beyond the one held is dropped, not waited on.
	for range 2 {
		h.clock.advance(time.Second)
		require.NoError(t, g.sample())
	}
	assert.Len(t, g.freeReq, 1)
	assert.False(t, w.finished())

	close(release)
	require.Eventually(t, func() bool { return len(g.request) == 1 }, 5*time.Second, time.Millisecond,
		"a fresh sample is asked for after the call")
	<-entered // the request held while the first call ran
}
