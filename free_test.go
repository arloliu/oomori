package oomori

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stuck is a guard whose whole budget of 100 is held by r, with a Reserve of 50, w, waiting in line.
type stuck struct {
	h *harness
	g *guard
	r Reservation
	w *pendingReserve
}

// stuckGuard returns a stuck guard on which returning memory to the system does nothing.
func stuckGuard(t *testing.T, opts ...Option) stuck {
	t.Helper()
	h := newHarness(100)
	g := h.guard(t, append([]Option{WithInterval(100 * time.Millisecond)}, opts...)...)
	g.seams.freeOS = func() {}
	r := reserve(t, g, 100)

	return stuck{h, g, r, lineUp(t, t.Context(), g, 50)}
}

// requested reports whether the guard asked for memory to be returned, and takes the request.
func requested(g *guard) bool {
	select {
	case <-g.freeReq:
		return true
	default:
		return false
	}
}

// call takes a call that was asked for, lets it run for d and ends it, as freeLoop would.
func call(t *testing.T, h *harness, g *guard, d time.Duration) {
	t.Helper()
	require.True(t, requested(g), "a call was asked for")
	h.clock.advance(d)
	g.freeOnce()
}

// gapAfterCall checks that, with the head still first, no call is asked for until want after the last one ended.
func gapAfterCall(t *testing.T, h *harness, g *guard, want time.Duration) {
	t.Helper()
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "at the end of the call")
	h.clock.advance(want - time.Millisecond)
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "just before %v", want)
	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
}

func TestWithoutFreeOSMemory(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t, WithoutFreeOSMemory())
	g, w := s.g, s.w
	for range 3 {
		require.NoError(t, g.sample())
	}
	assert.Empty(t, g.freeReq)
	assert.False(t, w.finished())
}

func TestFreeOSMemoryOnceTheHeadWaitedTwoSamples(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g

	require.NoError(t, g.sample())
	assert.False(t, requested(g), "one sample waited through")
	require.NoError(t, g.sample())
	require.True(t, requested(g), "two samples waited through")

	// While the call runs, however long, no other is asked for.
	for range 3 {
		h.clock.advance(time.Second)
		require.NoError(t, g.sample())
	}
	assert.False(t, requested(g))
}

func TestFreeOSMemorySpacedFromTheEndOfACallAndDoubled(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())

	// A call of 3 s, longer than the stale age; the head still waits after it, so the gap doubles from 1 s.
	call(t, h, g, 3*time.Second)
	gapAfterCall(t, h, g, 2*time.Second)
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 4*time.Second)
	assert.True(t, requested(g))
}

func TestFreeOSMemoryGapStopsAtTwoMinutes(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	g.mu.Lock()
	g.freeGap = 100 * time.Second
	g.mu.Unlock()

	call(t, h, g, 0)
	gapAfterCall(t, h, g, maxFreeGap)
	assert.True(t, requested(g))
}

func TestFreeOSMemoryGapResetsWhenTheHeadIsAdmitted(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g, r, head := s.h, s.g, s.r, s.w
	next := lineUp(t, t.Context(), g, 60)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	call(t, h, g, 0)
	require.NoError(t, g.sample())
	g.mu.Lock()
	assert.Equal(t, 2*time.Second, g.freeGap)
	g.mu.Unlock()

	// The room comes back: the head of 50 is admitted, the next of 60 does not fit in the 50 left.
	r.Release()
	require.NoError(t, g.sample())
	head.wait(t)
	require.NoError(t, head.err)
	require.False(t, next.finished())

	g.mu.Lock()
	assert.Zero(t, g.freeGap, "back to the stale age")
	g.mu.Unlock()
	h.clock.advance(time.Second)
	require.NoError(t, g.sample())
	assert.True(t, requested(g), "the new head waited two samples, one stale age after the call")
}

func TestFreeOSMemoryGapKeptWhenTheHeadGivesUp(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t, WithInterval(100*time.Millisecond))
	g.seams.freeOS = func() {}
	reserve(t, g, 100)
	ctx, cancel := context.WithCancel(t.Context())
	head := lineUp(t, ctx, g, 60)
	lineUp(t, t.Context(), g, 50)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	call(t, h, g, 0)
	require.NoError(t, g.sample())

	cancel()
	head.wait(t)
	// The new head waits two samples, and the gap is still 2 s.
	h.clock.advance(time.Second)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	assert.False(t, requested(g))
	h.clock.advance(time.Second)
	require.NoError(t, g.sample())
	assert.True(t, requested(g))
}

func TestFreeOSMemoryJudgedOnlyBySampleBegunAfterTheCall(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	require.True(t, requested(g))

	// The call ends while a sample reads: that sample began before the end and does not judge the call.
	g.seams.hooks.beforePublish = func() {
		h.clock.advance(10 * time.Millisecond)
		g.freeOnce()
	}
	require.NoError(t, g.sample())
	g.seams.hooks.beforePublish = nil
	g.mu.Lock()
	assert.Zero(t, g.freeGap)
	g.mu.Unlock()

	require.NoError(t, g.sample())
	g.mu.Lock()
	assert.Equal(t, 2*time.Second, g.freeGap)
	g.mu.Unlock()
}

func TestFreeOSMemoryRunsApartFromTheSampler(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g, w := s.h, s.g, s.w
	entered, release := make(chan struct{}, 4), make(chan struct{})
	g.seams.freeOS = func() {
		entered <- struct{}{}
		<-release
	}
	g.done.Go(g.freeLoop)

	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	<-entered
	// The call is held; samples still publish, and none asks for another call.
	for range 2 {
		h.clock.advance(time.Second)
		require.NoError(t, g.sample())
	}
	assert.Empty(t, g.freeReq)
	assert.False(t, w.finished())

	close(release)
	require.Eventually(t, func() bool { return len(g.request) == 1 }, 5*time.Second, time.Millisecond,
		"a fresh sample is asked for after the call")
	assert.Empty(t, entered, "no call follows straight after")
}

func TestFreeOSMemoryGapResetsWhenAWaiterBehindALargeOneIsAdmitted(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t, WithInterval(100*time.Millisecond))
	g.seams.freeOS = func() {}
	r := reserve(t, g, 100)
	large := lineUp(t, t.Context(), g, 200)
	small := lineUp(t, t.Context(), g, 50)
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	call(t, h, g, 0)
	require.NoError(t, g.sample())
	g.mu.Lock()
	assert.Equal(t, 2*time.Second, g.freeGap)
	g.mu.Unlock()

	// The line passes over the request larger than the whole budget and admits the one behind it.
	r.Release()
	require.NoError(t, g.sample())
	small.wait(t)
	require.False(t, large.finished())
	g.mu.Lock()
	assert.Zero(t, g.freeGap)
	g.mu.Unlock()
}

// roomGuard returns a guard on a host of 1000 with 50 available, interval 100 ms and stale age 1 s,
// whose Go runtime holds heap objects of 100: less room than it could give back.
func roomGuard(t *testing.T, opts ...Option) (*harness, *guard) {
	t.Helper()
	h := newHarness(1000)
	h.reads.set(func(f *fakeReads) {
		f.available = 50
		f.rt.objects = 100
	})
	g := h.guard(t, append([]Option{WithInterval(100 * time.Millisecond)}, opts...)...)
	g.seams.freeOS = func() {}

	return h, g
}

func TestFreeOSMemoryWhenTheRoomIsLessThanWhatTheRuntimeCouldGiveBack(t *testing.T) {
	t.Parallel()
	h, g := roomGuard(t)
	require.True(t, requested(g), "the first sample, in New, found 50 of room and 100 to give back")

	// While the call runs no other is asked for.
	require.NoError(t, g.sample())
	assert.False(t, requested(g))

	// The room grew: the gap stays the stale age.
	h.clock.advance(10 * time.Millisecond)
	g.freeOnce()
	h.reads.set(func(f *fakeReads) { f.available = 60 })
	gapAfterCall(t, h, g, time.Second)
	assert.True(t, requested(g), "the room is still short, one stale age after the call ended")

	// The room did not grow: the gap doubles.
	g.freeOnce()
	gapAfterCall(t, h, g, 2*time.Second)
	assert.True(t, requested(g))
}

func TestFreeOSMemoryNotForTheRoomWhenEnoughOrLittleToGiveBack(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(f *fakeReads){
		"room at least what could be given back": func(f *fakeReads) { f.available = 100 },
		"less than a hundredth of the total":     func(f *fakeReads) { f.rt.objects, f.rt.heapFree = 5, 4 },
	} {
		h := newHarness(1000)
		h.reads.set(func(f *fakeReads) {
			f.available = 50
			f.rt.objects = 100
			set(f)
		})
		g := h.guard(t)
		assert.False(t, requested(g), name)
	}

	_, g := roomGuard(t, WithoutFreeOSMemory())
	assert.False(t, requested(g), "turned off")
}

func TestReclaimable(t *testing.T) {
	t.Parallel()
	assert.Equal(t, uint64(330), goRuntime{objects: 300, heapFree: 30}.reclaimable())
}
