package oomori

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pendingReserve is a call to Reserve running in its own goroutine.
type pendingReserve struct {
	r    Reservation
	err  error
	done chan struct{}
}

// lineUp starts Reserve(n) and returns once it waits in line, behind the ones already there.
func lineUp(t *testing.T, ctx context.Context, g *Guard, n int64) *pendingReserve {
	t.Helper()
	before := g.queued.Load()
	p := &pendingReserve{done: make(chan struct{})}
	go func() {
		p.r, p.err = g.Reserve(ctx, n)
		close(p.done)
	}()
	require.Eventually(t, func() bool { return g.queued.Load() == before+1 }, 5*time.Second, time.Millisecond)

	return p
}

func (p *pendingReserve) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *pendingReserve) wait(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Reserve did not return")
	}
}

func TestQueueServedInOrderAcrossSamples(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t)
	held := reserve(t, g, 100)
	a := lineUp(t, t.Context(), g, 60)
	b := lineUp(t, t.Context(), g, 30)
	c := lineUp(t, t.Context(), g, 50)

	held.Release()
	require.NoError(t, g.sample()) // 100 comes back: a and b fit, c does not
	a.wait(t)
	b.wait(t)
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	assert.Equal(t, int64(60), a.r.bytes)
	assert.Equal(t, int64(30), b.r.bytes)
	assert.False(t, c.finished())
	assert.Equal(t, int64(10), g.Available())

	late := lineUp(t, t.Context(), g, 5)
	assert.False(t, late.finished(), "a later Reserve does not pass an earlier one, though 10 bytes are free")
	_, err := g.TryReserve(5)
	require.NoError(t, err, "TryReserve is not held back by the line")

	a.r.Release()
	require.NoError(t, g.sample())
	c.wait(t)
	late.wait(t)
	require.NoError(t, c.err)
	require.NoError(t, late.err)
	assert.Zero(t, g.Stats().Rejections)
}

func TestQueueRequestLargerThanTheBudgetIsPassedOver(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t)
	held := reserve(t, g, 100)
	ctx, cancel := context.WithCancel(t.Context())
	huge := lineUp(t, ctx, g, 500)
	small := lineUp(t, t.Context(), g, 10)

	held.Release()
	require.NoError(t, g.sample())
	small.wait(t)
	require.NoError(t, small.err)
	assert.False(t, huge.finished(), "it keeps its place until the budget grows or its context ends")

	h.setHost(1000)
	require.NoError(t, g.sample())
	huge.wait(t)
	require.NoError(t, huge.err)
	assert.Equal(t, int64(500), huge.r.bytes)
	cancel()
}

func TestQueueHeadGivingUpServesTheOnesBehind(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t)
	held := reserve(t, g, 50)
	ctx, cancel := context.WithCancel(t.Context())
	head := lineUp(t, ctx, g, 80)
	behind := lineUp(t, t.Context(), g, 30)
	assert.False(t, behind.finished(), "30 of the 50 free bytes would fit, but the head is first")

	cancel()
	head.wait(t)
	require.ErrorIs(t, head.err, context.Canceled)
	behind.wait(t)
	require.NoError(t, behind.err, "the room there is goes to the next in line at once")
	assert.Equal(t, int64(20), g.Available())
	assert.Equal(t, uint64(1), g.Stats().Rejections)
	held.Release()
}

func TestQueueOnlyTheRoomLeftAfterADeficitIsHandedOut(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t)
	reserve(t, g, 100)
	h.setHost(50)
	require.NoError(t, g.sample())
	require.Equal(t, int64(-50), g.Available())
	w := lineUp(t, t.Context(), g, 30)

	h.setHost(110) // 60 more, of which 50 pay the deficit
	require.NoError(t, g.sample())
	assert.Equal(t, int64(10), g.Available())
	assert.False(t, w.finished(), "10 bytes are left, and the line asks for 30")

	h.setHost(130)
	require.NoError(t, g.sample())
	w.wait(t)
	require.NoError(t, w.err)
	assert.Zero(t, g.Available())
}

func TestQueueCloseAndStaleDecideEveryWaiter(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		policy StalePolicy
		change func(h *harness, g *Guard)
		want   error
	}{
		"closed":        {StaleReject, func(_ *harness, g *Guard) { _ = g.Close() }, ErrClosed},
		"stale, reject": {StaleReject, func(h *harness, g *Guard) { h.clock.advance(2 * time.Second); g.watch() }, ErrStale},
		"stale, admit":  {StaleAdmit, func(h *harness, g *Guard) { h.clock.advance(2 * time.Second); g.watch() }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(100)
			g := h.guard(t, WithInterval(100*time.Millisecond), WithStalePolicy(tt.policy))
			reserve(t, g, 100)
			waiters := []*pendingReserve{lineUp(t, t.Context(), g, 10), lineUp(t, t.Context(), g, 20)}

			tt.change(h, g)
			for _, w := range waiters {
				w.wait(t)
				if tt.want == nil {
					require.NoError(t, w.err)
					assert.Zero(t, w.r, "admitted without accounting")
				} else {
					require.ErrorIs(t, w.err, tt.want)
				}
			}
			assert.Zero(t, g.queued.Load())
			assert.Zero(t, g.Stats().Rejections)
		})
	}
}

func TestReserveLargeRechecksTheStateAfterItsFreshSample(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change func(h *harness, g *Guard)
		want   error
	}{
		"stale":  {func(h *harness, g *Guard) { h.clock.advance(2 * time.Second); g.watch() }, ErrStale},
		"closed": {func(_ *harness, g *Guard) { _ = g.Close() }, ErrClosed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			g := h.guard(t, WithInterval(100*time.Millisecond), WithLargeThreshold(10))
			waiting := make(chan struct{})
			g.seams.hooks.afterRequest = func() { close(waiting) }

			result := make(chan error)
			go func() {
				_, err := g.Reserve(t.Context(), 10)
				result <- err
			}()
			<-waiting // the sampler is not running, so the fresh sample never comes
			tt.change(h, g)
			require.ErrorIs(t, <-result, tt.want, "room is free, but the state decides first")
			assert.Equal(t, int64(1000), g.Available())
		})
	}
}

// A waiter that needs the room that was there and the room a sample brings gets both in one step:
// a TryReserve that only the new room lets in never takes it first.
func TestQueueWaiterTakesOldAndNewRoomAtOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t)
	held := reserve(t, g, 40)
	w := lineUp(t, t.Context(), g, 90)

	stop := make(chan struct{})
	var admitted atomic.Int64
	var others sync.WaitGroup
	for range 4 {
		others.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := g.TryReserve(80); err == nil {
					admitted.Add(1)
				}
			}
		})
	}
	held.Release()
	require.NoError(t, g.sample())
	w.wait(t)
	close(stop)
	others.Wait()

	require.NoError(t, w.err)
	assert.Zero(t, admitted.Load(), "no other caller got in between the two parts of the room")
	assert.Equal(t, int64(10), g.Available())
}
