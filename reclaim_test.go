package oomori

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pendingReclaim is a call to Reclaim running in its own goroutine.
type pendingReclaim struct {
	got  Reclaimed
	err  error
	done chan struct{}
}

// reclaim starts Reclaim and returns once it waits for its collection.
func reclaim(t *testing.T, g *Guard) *pendingReclaim {
	t.Helper()
	ctx, cancel := newSignalCtx(t)
	t.Cleanup(cancel)
	p := &pendingReclaim{done: make(chan struct{})}
	go func() {
		p.got, p.err = g.Reclaim(ctx)
		close(p.done)
	}()
	select {
	case <-ctx.waiting:
	case <-p.done:
		t.Fatalf("Reclaim returned without waiting: %+v, %v", p.got, p.err)
	}

	return p
}

func (p *pendingReclaim) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *pendingReclaim) wait(t *testing.T) Reclaimed {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Reclaim did not return")
	}
	require.NoError(t, p.err)

	return p.got
}

// reclaimGuard is a guard with 100 available of 1000, an interval of 100 ms, and a call to return memory that does nothing.
func reclaimGuard(t *testing.T, opts ...Option) (*harness, *Guard) {
	t.Helper()
	h := newHarness(1000)
	h.reads.set(func(f *fakeReads) { f.available, f.rt.total = 100, 1000 })
	g := h.guard(t, append([]Option{WithInterval(100 * time.Millisecond)}, opts...)...)
	g.seams.freeOS = func() {}

	return h, g
}

func TestReclaimCollectsThenWaitsForASampleTakenAfter(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	g.seams.freeOS = func() { h.clock.advance(10 * time.Millisecond) }
	p := reclaim(t, g)

	call(t, h, g, 0)
	assert.False(t, p.finished(), "the call ended, and no sample was taken after it")
	h.reads.set(func(f *fakeReads) { f.hostErr = errors.New("unreadable") })
	require.Error(t, g.sample())
	assert.False(t, p.finished(), "a sample that failed reports no room")

	h.reads.set(func(f *fakeReads) { f.available, f.hostErr = 600, nil })
	require.NoError(t, g.sample())
	got := p.wait(t)
	assert.Equal(t, Reclaimed{Available: 600, Collected: true, RetryAfter: 200 * time.Millisecond}, got,
		"20 times the call of 10 ms")
	assert.Equal(t, uint64(1), g.Stats().FreeCalls)
}

func TestReclaimIgnoresASampleThatBeganBeforeTheCallEnded(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	gt := newGate()
	g.seams.hooks.beforePublish = gt.hook
	p := reclaim(t, g)

	sampled := make(chan error, 1)
	go func() { sampled <- g.sample() }()
	gt.wait()
	call(t, h, g, 0)
	gt.open()
	require.NoError(t, <-sampled)
	assert.False(t, p.finished(), "that sample read the memory before the collection ended")

	require.NoError(t, g.sample())
	p.wait(t)
}

func TestReclaimCallersBeforeTheCollectionShareIt(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	first, second := reclaim(t, g), reclaim(t, g)

	call(t, h, g, 0)
	require.NoError(t, g.sample())
	assert.True(t, first.wait(t).Collected)
	assert.True(t, second.wait(t).Collected)
	assert.Equal(t, uint64(1), g.Stats().FreeCalls)
	assert.False(t, requested(g))
}

func TestReclaimInsideTheGapDoesNotCollectAndIsMadeUpOnce(t *testing.T) {
	t.Parallel()
	// The guard's own calls are off: the call made up is Reclaim's.
	h, g := reclaimGuard(t, WithoutFreeOSMemory())
	g.seams.freeOS = func() { h.clock.advance(10 * time.Millisecond) }
	p := reclaim(t, g)
	call(t, h, g, 0)
	require.NoError(t, g.sample())
	p.wait(t)

	h.clock.advance(50 * time.Millisecond)
	got, err := g.Reclaim(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Reclaimed{Available: 100, RetryAfter: 150 * time.Millisecond}, got)
	assert.False(t, requested(g))

	h.clock.advance(149 * time.Millisecond)
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "just inside the gap")
	h.clock.advance(time.Millisecond)
	require.NoError(t, g.sample())
	call(t, h, g, 0)

	h.clock.advance(time.Second)
	require.NoError(t, g.sample())
	assert.False(t, requested(g), "the call is made up once")
}

func TestReclaimIsNotHeldByACallOfTheGuardsOwn(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	g.mu.Lock()
	// The guard's own call took a second and ended now: its own gap is 20 s.
	g.lastFree, g.lastCall = h.clock.now(), time.Second
	g.mu.Unlock()

	// Inside one interval of any call nothing is collected.
	h.clock.advance(40 * time.Millisecond)
	got, err := g.Reclaim(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Reclaimed{Available: 100, RetryAfter: 60 * time.Millisecond}, got)

	h.clock.advance(60 * time.Millisecond)
	require.NoError(t, g.sample())
	g.seams.freeOS = func() { h.clock.advance(time.Second) }
	p := reclaim(t, g)
	call(t, h, g, 0)
	require.NoError(t, g.sample())
	got = p.wait(t)
	assert.True(t, got.Collected)
	assert.Equal(t, 20*time.Second, got.RetryAfter, "the call it waited for holds the next back")
}

func TestReclaimDuringACollectionIsOwedAnother(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	entered, release := make(chan struct{}, 4), make(chan struct{}, 4)
	g.seams.freeOS = func() {
		entered <- struct{}{}
		<-release
	}
	g.done.Go(g.freeLoop)
	p := reclaim(t, g)
	<-entered

	// What this caller dropped may survive the collection that already runs.
	got, err := g.Reclaim(t.Context())
	require.NoError(t, err)
	assert.False(t, got.Collected)
	assert.Equal(t, 100*time.Millisecond, got.RetryAfter)

	release <- struct{}{}
	require.Eventually(t, func() bool { return g.Stats().FreeCalls == 1 }, 5*time.Second, time.Millisecond)
	require.NoError(t, g.sample())
	assert.True(t, p.wait(t).Collected)
	assert.Empty(t, entered, "inside the gap")

	h.clock.advance(100 * time.Millisecond)
	require.NoError(t, g.sample())
	<-entered
	release <- struct{}{}
}

func TestReclaimIsNotHeldByTheGapOfCallsThatDidNotHelp(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	g.mu.Lock()
	// The gap stands at 30 s, and the last call the net asked for.
	g.freeGap, g.freeNet, g.lastFree = maxFreeGap, true, h.clock.now()
	g.mu.Unlock()
	h.clock.advance(100 * time.Millisecond)

	p := reclaim(t, g)
	call(t, h, g, 0)
	require.NoError(t, g.sample())
	assert.True(t, p.wait(t).Collected)
	g.mu.Lock()
	defer g.mu.Unlock()
	assert.False(t, g.freeNet, "the call was asked for, not the net's")
	assert.Equal(t, maxFreeGap, g.freeGap, "a call that did not help is judged like any other")
}

func TestReclaimEndsWhenClosedStaleOrCancelled(t *testing.T) {
	t.Parallel()
	changes := map[string]struct {
		policy StalePolicy
		change func(h *harness, g *Guard, cancel context.CancelFunc)
		want   error
	}{
		"closed": {StaleReject, func(_ *harness, g *Guard, _ context.CancelFunc) { _ = g.Close() }, ErrClosed},
		"stale, reject": {StaleReject, func(h *harness, g *Guard, _ context.CancelFunc) {
			h.clock.advance(2 * time.Second)
			g.watch()
		}, ErrStale},
		"stale, admit": {StaleAdmit, func(h *harness, g *Guard, _ context.CancelFunc) {
			h.clock.advance(2 * time.Second)
			g.watch()
		}, ErrStale},
		"cancelled": {StaleReject, func(_ *harness, _ *Guard, cancel context.CancelFunc) { cancel() }, context.Canceled},
	}
	for name, tt := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, g := reclaimGuard(t, WithStalePolicy(tt.policy))
			ctx, cancel := newSignalCtx(t)
			defer cancel()
			result := make(chan error)
			go func() {
				_, err := g.Reclaim(ctx)
				result <- err
			}()
			<-ctx.waiting
			tt.change(h, g, cancel)
			require.ErrorIs(t, <-result, tt.want)
		})
	}
}

func TestReclaimOnArrival(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t, WithStalePolicy(StaleAdmit))
	_, err := g.Reclaim(doneCtx(t))
	require.ErrorIs(t, err, context.Canceled)
	assert.False(t, requested(g))

	h.clock.advance(2 * time.Second)
	g.watch()
	_, err = g.Reclaim(t.Context())
	require.ErrorIs(t, err, ErrStale, "under StaleAdmit too")

	require.NoError(t, g.Close())
	_, err = g.Reclaim(doneCtx(t))
	require.ErrorIs(t, err, ErrClosed, "closed comes before the context")
	assert.False(t, requested(g))
}

func TestReclaimWithoutACallToMake(t *testing.T) {
	t.Parallel()
	_, g := reclaimGuard(t)
	g.seams.freeOS = nil
	got, err := g.Reclaim(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Reclaimed{Available: 100}, got)

	u := unsupported(t)
	got, err = u.Reclaim(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Reclaimed{Available: math.MaxInt64}, got)
	assert.Equal(t, LevelNormal, u.Level())

	free := Unlimited()
	got, err = free.Reclaim(t.Context())
	require.NoError(t, err)
	assert.Equal(t, Reclaimed{Available: math.MaxInt64}, got)
	assert.Equal(t, LevelNormal, free.Level())
	require.NoError(t, free.Close())
	_, err = free.Reclaim(t.Context())
	require.ErrorIs(t, err, ErrClosed)
}

// A second collection that ends while a sample runs must not take that sample from the caller of the first:
// the sample began after the first collection ended, and that is what its caller waits for.
func TestReclaimKeepsItsSampleWhenAnotherCollectionEnds(t *testing.T) {
	t.Parallel()
	h, g := reclaimGuard(t)
	p := reclaim(t, g)
	call(t, h, g, 0)

	gt := newGate()
	g.seams.hooks.beforePublish = gt.hook
	sampled := make(chan error, 1)
	go func() { sampled <- g.sample() }()
	gt.wait()
	g.mu.Lock()
	g.startFree(false)
	g.mu.Unlock()
	call(t, h, g, 0)
	gt.open()
	require.NoError(t, <-sampled)

	assert.True(t, p.wait(t).Collected, "the sample that began after the caller's collection serves it")
	assert.Equal(t, uint64(2), g.Stats().FreeCalls)
}
