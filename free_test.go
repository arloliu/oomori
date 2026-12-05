package oomori

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stuck is a guard whose whole budget of 100 is held by r, with a Reserve of 50, w, waiting in line.
type stuck struct {
	h *harness
	g *Guard
	r Reservation
	w *pendingReserve
}

// stuckGuard returns a stuck guard on which returning memory to the system does nothing.
func stuckGuard(t *testing.T, opts ...Option) stuck {
	t.Helper()
	h := newHarness(100)
	h.reads.set(func(f *fakeReads) { f.rt.total = 1000 })
	g := h.guard(t, append([]Option{WithInterval(100 * time.Millisecond)}, opts...)...)
	g.seams.freeOS = func() {}
	r := reserve(t, g, 100)

	return stuck{h, g, r, lineUp(t, t.Context(), g, 50)}
}

// requested reports whether the guard asked for memory to be returned, and takes the request.
func requested(g *Guard) bool {
	select {
	case <-g.freeReq:
		return true
	default:
		return false
	}
}

// call takes a call that was asked for, lets it run for d and ends it, as freeLoop would.
func call(t *testing.T, h *harness, g *Guard, d time.Duration) {
	t.Helper()
	require.True(t, requested(g), "a call was asked for")
	h.clock.advance(d)
	g.freeOnce()
}

// gapAfterCall checks that, with the head still first, no call is asked for until want after the last one ended.
func gapAfterCall(t *testing.T, h *harness, g *Guard, want time.Duration) {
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

func TestFreeOSMemoryGapStopsAtMaxFreeGap(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	g.mu.Lock()
	g.freeGap = 25 * time.Second
	g.mu.Unlock()

	call(t, h, g, 0)
	gapAfterCall(t, h, g, maxFreeGap)
	assert.True(t, requested(g))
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

func roomGuard(t *testing.T, opts ...Option) (*harness, *Guard) {
	t.Helper()
	h := newHarness(1000)
	h.reads.set(func(f *fakeReads) {
		f.available = 50
		f.rt.objects, f.rt.total = 100, 1000
	})
	g := h.guard(t, append([]Option{WithInterval(100 * time.Millisecond)}, opts...)...)
	g.seams.freeOS = func() {}

	return h, g
}

func TestFreeOSMemoryNotForTheRoomWhenEnoughOrLittleToGiveBack(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(f *fakeReads){
		"room at least what could be given back":  func(f *fakeReads) { f.available = 100 },
		"less than a hundredth of the total":      func(f *fakeReads) { f.rt.objects, f.rt.heapFree = 5, 4 },
		"the objects live at the last collection": func(f *fakeReads) { f.rt.live = 100 },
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

// giveBack makes each call to return memory lower what the runtime holds by n bytes, as the runtime would report.
func giveBack(h *harness, g *Guard, n uint64) {
	g.seams.freeOS = func() { h.reads.set(func(f *fakeReads) { f.rt.released += n }) }
}

func TestFreeOSMemorySpacedFromTheEndOfACallAndDoubled(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())

	// A call of 3 s that gives nothing back: the gap doubles from one interval.
	call(t, h, g, 3*time.Second)
	gapAfterCall(t, h, g, 200*time.Millisecond)
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 400*time.Millisecond)
	assert.True(t, requested(g))
}

func TestFreeOSMemoryGapByWhatACallGaveBack(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 200*time.Millisecond)

	// What the runtime holds fell by a hundredth of the total of 100: the call helped, and the gap doubles all the same.
	giveBack(h, g, 1)
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 400*time.Millisecond)
	require.True(t, requested(g))
	g.mu.Lock()
	assert.Equal(t, 400*time.Millisecond, g.freeGap)
	g.mu.Unlock()
}

func TestFreeOSMemoryGapKeptWhenAWaiterIsAdmitted(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g, r, head := s.h, s.g, s.r, s.w
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	call(t, h, g, 0)

	// The call gave nothing back; the room comes back by a release, which the call did not make.
	r.Release()
	require.NoError(t, g.sample())
	head.wait(t)
	require.NoError(t, head.err)
	g.mu.Lock()
	assert.Equal(t, 200*time.Millisecond, g.freeGap)
	g.mu.Unlock()
}

func TestFreeOSMemoryJudgedAfterAFailedRead(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())
	g.seams.freeOS = func() { h.reads.set(func(f *fakeReads) { f.rtErr = assert.AnError }) }

	call(t, h, g, 0)
	g.mu.Lock()
	assert.Equal(t, 100*time.Millisecond, g.freeGap, "a call of the guard's own that could not be judged grows the gap as one that helped")
	g.mu.Unlock()
}

func TestFreeOSMemoryWhenTheRoomIsLessThanTheGarbage(t *testing.T) {
	t.Parallel()
	h, g := roomGuard(t)
	require.True(t, requested(g), "the first sample, in New, found 50 of room and 100 of garbage")

	// While the call runs no other is asked for.
	require.NoError(t, g.sample())
	assert.False(t, requested(g))

	// The call lowered what the runtime holds by a hundredth of the total: the gap stays one interval.
	giveBack(h, g, 10)
	h.clock.advance(10 * time.Millisecond)
	g.freeOnce()
	gapAfterCall(t, h, g, 100*time.Millisecond)
	assert.True(t, requested(g), "the room is still short, one interval after the call ended")

	// The call lowered it by less: the gap doubles.
	giveBack(h, g, 9)
	g.freeOnce()
	gapAfterCall(t, h, g, 200*time.Millisecond)
	assert.True(t, requested(g))
}

func TestFreeOSMemoryOnceNoCollectionCompletedForNetAge(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	h.reads.set(func(f *fakeReads) {
		f.available = 50
		f.rt.objects, f.rt.live, f.rt.cycles, f.rt.total = 100, 100, 3, 1000
	})
	g := h.guard(t, WithInterval(100*time.Millisecond))
	g.seams.freeOS = func() {}
	assert.False(t, requested(g), "every object was live at the last collection")

	// A collection completes 10 s in, and the age starts again.
	h.clock.advance(10 * time.Second)
	h.reads.set(func(f *fakeReads) { f.rt.cycles = 4 })
	require.NoError(t, g.sample())
	h.clock.advance(netAge - time.Millisecond)
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "just before netAge without a collection")
	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	require.True(t, requested(g))

	// The call collects and gives nothing back: the gap goes to maxFreeGap, not to two intervals,
	// and the net waits twice netAge, then maxNetGap and no longer.
	for i, want := range []time.Duration{2 * netAge, maxNetGap, maxNetGap} {
		h.reads.set(func(f *fakeReads) { f.rt.cycles++ })
		g.freeOnce()
		g.mu.Lock()
		assert.Equal(t, maxFreeGap, g.freeGap, "call %d", i)
		g.mu.Unlock()
		require.NoError(t, g.sample())
		h.clock.advance(want - time.Millisecond)
		require.NoError(t, g.sample())
		assert.False(t, requested(g), "call %d, just before %v", i, want)
		h.clock.advance(time.Millisecond)
		require.NoError(t, g.sample())
		require.True(t, requested(g), "call %d, after %v", i, want)
	}

	// A call that helps and leaves the room short does not bring the net back.
	g.seams.freeOS = func() { h.reads.set(func(f *fakeReads) { f.rt.released += 10; f.rt.cycles++ }) }
	g.freeOnce()
	require.NoError(t, g.sample())
	h.clock.advance(maxNetGap - time.Millisecond)
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "just before maxNetGap after a call that helped")

	// A sample with room for every heap object does: the next time the room is short, netAge is enough.
	h.reads.set(func(f *fakeReads) { f.available = 500 })
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "room for every heap object")
	h.reads.set(func(f *fakeReads) { f.available = 50 })
	require.NoError(t, g.sample())
	assert.True(t, requested(g))
}

func TestFreeOSMemoryJudgedByWhatTheRuntimeHolds(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())

	// The heap grew into memory not yet backed: more is released, and the runtime holds as much as before.
	g.seams.freeOS = func() {
		h.reads.set(func(f *fakeReads) {
			f.rt.total += 10
			f.rt.released += 10
		})
	}
	call(t, h, g, 0)
	gapAfterCall(t, h, g, 200*time.Millisecond)
	assert.True(t, requested(g))
	st := g.Stats()
	assert.Equal(t, uint64(1), st.FreeCalls)
	assert.Zero(t, st.FreeCallsHelped)

	giveBack(h, g, 1)
	g.freeOnce()
	st = g.Stats()
	assert.Equal(t, uint64(2), st.FreeCalls)
	assert.Equal(t, uint64(1), st.FreeCallsHelped)
}

func TestFreeOSMemoryGapAtLeastTwentyTimesTheLastCall(t *testing.T) {
	t.Parallel()
	s := stuckGuard(t)
	h, g := s.h, s.g
	require.NoError(t, g.sample())
	require.NoError(t, g.sample())

	// A call of 200 ms that helps: the gap is 4 s, not one interval.
	g.seams.freeOS = func() {
		h.clock.advance(200 * time.Millisecond)
		h.reads.set(func(f *fakeReads) { f.rt.released++ })
	}
	require.True(t, requested(g))
	g.freeOnce()
	gapAfterCall(t, h, g, 4*time.Second)
	assert.True(t, requested(g))

	// A short call that helps doubles it: the gap does not follow the last call alone.
	giveBack(h, g, 1)
	g.freeOnce()
	gapAfterCall(t, h, g, 8*time.Second)
	assert.True(t, requested(g))
}

func TestFreeOSMemoryNetWaitsForTheJitter(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	h.reads.set(func(f *fakeReads) {
		f.available = 50
		f.rt.objects, f.rt.live = 100, 100
	})
	s := h.seams()
	// Half of the half of netAge that the jitter may add; a second draw would be a different one.
	draws := []float64{0.5, 0.9}
	s.jitter = func() float64 {
		d := draws[0]
		draws = draws[1:]

		return d
	}
	g, err := newGuard(s, "", []Option{WithSafetyMargin(0), WithInterval(100 * time.Millisecond)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })

	h.clock.advance(netAge)
	require.NoError(t, g.sample())
	assert.False(t, requested(g))
	h.clock.advance(netAge/4 - time.Millisecond)
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "drawn once for a collection, not at each sample")
	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	assert.True(t, requested(g))
	assert.Len(t, draws, 1)
}

func TestGarbage(t *testing.T) {
	t.Parallel()
	assert.Equal(t, uint64(230), goRuntime{objects: 300, live: 100, heapFree: 30}.garbage())
	assert.Equal(t, uint64(30), goRuntime{objects: 300, live: 350, heapFree: 30}.garbage(), "live read after the objects")
}

// Under a bound of less than 100 bytes a hundredth of the total is no byte at all:
// the threshold stays at one byte, or a call that returned nothing would count as one that helped.
func TestHundredthIsAtLeastOneByte(t *testing.T) {
	t.Parallel()
	assert.Equal(t, uint64(1), hundredth(0))
	assert.Equal(t, uint64(1), hundredth(99))
	assert.Equal(t, uint64(1), hundredth(100))
	assert.Equal(t, uint64(10), hundredth(1000))

	h := newHarness(50)
	g := h.guard(t)
	g.seams.freeOS = func() {}
	g.mu.Lock()
	g.startFree(false)
	g.mu.Unlock()
	call(t, h, g, 0)
	st := g.Stats()
	assert.Equal(t, uint64(1), st.FreeCalls)
	assert.Zero(t, st.FreeCallsHelped, "a call that lowered nothing did not help, whatever the total")
}
