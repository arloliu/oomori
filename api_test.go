package oomori

import (
	"context"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// signalCtx is a context that signals when a waiter first asks for its Done channel.
type signalCtx struct {
	context.Context
	once    sync.Once
	waiting chan struct{}
}

func newSignalCtx(t *testing.T) (*signalCtx, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())

	return &signalCtx{Context: ctx, waiting: make(chan struct{})}, cancel
}

func (c *signalCtx) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })

	return c.Context.Done()
}

func doneCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	return ctx
}

func TestAPISizes(t *testing.T) {
	t.Parallel()
	g := newHarness(1000).guard(t)

	_, err := g.TryReserve(-1)
	require.ErrorIs(t, err, ErrInvalidSize)
	_, err = g.Reserve(t.Context(), -1)
	require.ErrorIs(t, err, ErrInvalidSize)
	assert.False(t, g.CanAllocate(-1))

	r, err := g.TryReserve(0)
	require.NoError(t, err)
	assert.Zero(t, r)
	r, err = g.Reserve(t.Context(), 0)
	require.NoError(t, err)
	assert.Zero(t, r)
	assert.True(t, g.CanAllocate(0))
	assert.True(t, g.CanAllocate(1000))
	assert.False(t, g.CanAllocate(1001))
	assert.Equal(t, int64(1000), g.Available(), "CanAllocate reserves nothing")

	_, err = g.TryReserve(1001)
	require.ErrorIs(t, err, ErrInsufficientMemory)
	assert.Equal(t, uint64(1), g.Stats().Rejections, "CanAllocate is not counted")

	h := newHarness(1000)
	g = h.guard(t)
	reserve(t, g, 1000)
	h.setHost(500)
	require.NoError(t, g.sample())
	require.Negative(t, g.Available())
	assert.True(t, g.CanAllocate(0), "a size of 0 is admitted with a negative amount, as TryReserve admits it")
	_, err = g.TryReserve(0)
	require.NoError(t, err)
}

func TestAPIOrderOfChecksAtZero(t *testing.T) {
	t.Parallel()
	for _, state := range []State{StateStale, StateClosed} {
		t.Run(state.String(), func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			h.setHost(0)
			g := h.guard(t, WithInterval(100*time.Millisecond))
			want := ErrStale
			if state == StateClosed {
				require.NoError(t, g.Close())
				want = ErrClosed
			} else {
				h.clock.advance(2 * time.Second)
				g.watch()
			}
			require.Equal(t, state, g.stateNow())

			_, err := g.TryReserve(-1)
			require.ErrorIs(t, err, ErrInvalidSize, "the size is checked first")
			_, err = g.TryReserve(0)
			require.ErrorIs(t, err, want)
			_, err = g.TryReserve(5)
			require.ErrorIs(t, err, want, "the state is checked before the size fits")
			assert.False(t, g.CanAllocate(0))
			assert.Zero(t, g.Stats().Rejections)
		})
	}
}

func TestAPIDoneContextOnArrival(t *testing.T) {
	t.Parallel()
	setups := map[string]struct {
		policy StalePolicy
		setup  func(h *harness, g *Guard)
		want   error
	}{
		"healthy":  {StaleReject, func(*harness, *Guard) {}, context.Canceled},
		"degraded": {StaleReject, func(h *harness, g *Guard) { h.reads.hostErr = errRead; _ = g.sample() }, context.Canceled},
		"stale, reject": {StaleReject, func(h *harness, g *Guard) {
			h.clock.advance(2 * time.Second)
			g.watch()
		}, ErrStale},
		"stale, admit": {StaleAdmit, func(h *harness, g *Guard) {
			h.clock.advance(2 * time.Second)
			g.watch()
		}, context.Canceled},
		"closed": {StaleReject, func(_ *harness, g *Guard) { _ = g.Close() }, ErrClosed},
	}
	for name, tt := range setups {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			g := h.guard(t, WithInterval(100*time.Millisecond), WithStalePolicy(tt.policy))
			tt.setup(h, g)
			_, err := g.Reserve(doneCtx(t), 1)
			require.ErrorIs(t, err, tt.want)
			assert.Zero(t, g.Stats().Rejections)
		})
	}
	t.Run("unsupported", func(t *testing.T) {
		t.Parallel()
		g := unsupported(t)
		_, err := g.Reserve(doneCtx(t), 1)
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestAPIReleaseAfterCloseAndConcurrentClose(t *testing.T) {
	t.Parallel()
	g := newHarness(1000).guard(t)
	r := reserve(t, g, 100)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { assert.NoError(t, g.Close()) })
	}
	wg.Wait()
	require.NoError(t, g.Close(), "a second call does nothing")
	assert.Equal(t, StateClosed, g.Stats().State)

	r.Release()
	assert.Equal(t, int64(100), g.pending.Load(), "a release works after Close")
	r.Release()
	assert.Equal(t, int64(100), g.pending.Load())
}

func unsupported(t *testing.T, opts ...Option) *Guard {
	t.Helper()
	h := newHarness(0)
	s := h.seams()
	s.host, s.levels = nil, nil
	g, err := newGuard(s, "", opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })

	return g
}

func TestAPIUnsupported(t *testing.T) {
	t.Parallel()
	g := unsupported(t, WithLargeThreshold(1))

	assert.Equal(t, int64(math.MaxInt64), g.Available())
	assert.True(t, g.CanAllocate(1<<60))
	assert.False(t, g.CanAllocate(-1))
	r, err := g.TryReserve(1 << 60)
	require.NoError(t, err)
	assert.Zero(t, r)
	r, err = g.Reserve(t.Context(), 1<<60)
	require.NoError(t, err)
	assert.Zero(t, r)
	_, err = g.TryReserve(-1)
	require.ErrorIs(t, err, ErrInvalidSize)
	assert.Equal(t, StateUnsupported, g.Stats().State)

	require.NoError(t, g.Close())
	_, err = g.TryReserve(1)
	require.ErrorIs(t, err, ErrClosed)
	st := g.Stats()
	assert.Equal(t, StateClosed, st.State)
	assert.Empty(t, st.Tightest, "nothing was sampled, after Close too")

	s := newHarness(0).seams()
	s.host = nil
	_, err = newGuard(s, "0", nil)
	require.ErrorIs(t, err, ErrInvalidConfig, "a bad bound in the environment is an error there too")
	_, err = newGuard(s, "", []Option{WithSafetyMargin(1)})
	require.ErrorIs(t, err, ErrInvalidConfig)
}

// Unlimited is the unsupported mode on any platform, with no option and no variable read.
func TestAPIUnlimited(t *testing.T) {
	t.Setenv(envLimit, "0")
	_, bad := envBound("0")
	require.ErrorIs(t, bad, ErrInvalidConfig, "the value New would refuse")
	g := Unlimited()

	assert.Equal(t, int64(math.MaxInt64), g.Available())
	assert.True(t, g.CanAllocate(1<<60))
	r, err := g.TryReserve(1 << 60)
	require.NoError(t, err)
	r.Release()
	r, err = g.Reserve(t.Context(), 1<<60)
	require.NoError(t, err)
	r.Release()
	_, err = g.TryReserve(-1)
	require.ErrorIs(t, err, ErrInvalidSize)
	assert.Equal(t, StateUnsupported, g.Stats().State)

	require.NoError(t, g.Close())
	_, err = g.TryReserve(1)
	require.ErrorIs(t, err, ErrClosed)
}

func TestAPIThresholdOfZeroCausesNoSample(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t)
	g.start()
	before := h.reads.calls()
	for range 10 {
		r, err := g.TryReserve(50)
		require.NoError(t, err)
		r.Release()
	}
	assert.Equal(t, before, h.reads.calls())
}

func TestSlowPathRequestsBeforeTheSamplerStartsShareOneSample(t *testing.T) {
	t.Parallel()
	const callers = 64
	h := newHarness(1000)
	g := h.guard(t, WithLargeThreshold(10))
	var asked sync.WaitGroup
	asked.Add(callers)
	g.seams.hooks.afterRequest = asked.Done
	before := h.reads.calls()

	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			_, err := g.Reserve(t.Context(), 10)
			assert.NoError(t, err)
		})
	}
	asked.Wait()
	g.start()
	wg.Wait()
	assert.Equal(t, before+1, h.reads.calls())
}

func TestSlowPathRequestsDuringASampleCauseOneMore(t *testing.T) {
	t.Parallel()
	const callers = 64
	h := newHarness(1000)
	g := h.guard(t, WithLargeThreshold(10))
	gt := newGate()
	var asked sync.WaitGroup
	asked.Add(callers)
	g.seams.hooks.beforePublish = gt.hook
	g.seams.hooks.afterRequest = asked.Done
	before := h.reads.calls()
	g.start()
	g.request <- struct{}{}
	gt.wait()

	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			_, err := g.Reserve(t.Context(), 10)
			assert.NoError(t, err)
		})
	}
	asked.Wait()
	gt.open()
	wg.Wait()
	assert.Equal(t, before+2, h.reads.calls(), "the held sample and one that began after the requests")
}

func TestSlowPathSeesTheFreshSample(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithLargeThreshold(500))
	g.start()
	h.setHost(400) // the last published sample still says 1000
	assert.True(t, g.CanAllocate(600), "CanAllocate never waits and reads the number as it stands")
	_, err := g.TryReserve(1000)
	require.NoError(t, err, "TryReserve never waits, whatever the size")
	assert.Equal(t, h.reads.calls(), 1)

	h.setHost(1600)
	// The last published sample leaves no room; only the fresh one, taken for a large Reserve, has 600.
	r, err := g.Reserve(t.Context(), 600)
	require.NoError(t, err)
	assert.Equal(t, int64(600), r.bytes)
	assert.Zero(t, g.Available(), "judged on the fresh sample")
}

func TestTryReserveNeverWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithLargeThreshold(10))
	before := h.reads.calls()
	// The sampler is not running, so a wait for a fresh sample would never end.
	for _, n := range []int64{10, 500, 5000} {
		_, _ = g.TryReserve(n)
	}
	assert.Equal(t, before, h.reads.calls(), "no sample was asked for")
}

func TestSlowPathEndsWhenStaleOrClosed(t *testing.T) {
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
	<-waiting // the sampler is not running, so no fresh sample comes
	h.clock.advance(2 * time.Second)
	g.watch()
	require.ErrorIs(t, <-result, ErrStale)
}

func TestReserveWaitsForRoom(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t)
	held := reserve(t, g, 100)
	ctx, cancel := newSignalCtx(t)
	defer cancel()

	result := make(chan error)
	go func() {
		r, err := g.Reserve(ctx, 60)
		assert.Equal(t, int64(60), r.bytes)
		result <- err
	}()
	<-ctx.waiting
	for range 2 {
		require.NoError(t, g.sample()) // nothing released yet
	}
	held.Release()
	require.NoError(t, g.sample())
	require.NoError(t, <-result)
	assert.Zero(t, g.Stats().Rejections, "waking and trying again is not a rejection")
	assert.Equal(t, int64(40), g.Available())
}

func TestReserveWokenByCloseAndStale(t *testing.T) {
	t.Parallel()
	changes := map[string]struct {
		policy StalePolicy
		change func(h *harness, g *Guard)
		want   error
	}{
		"closed": {StaleReject, func(_ *harness, g *Guard) { _ = g.Close() }, ErrClosed},
		"stale, reject": {StaleReject, func(h *harness, g *Guard) {
			h.clock.advance(2 * time.Second)
			g.watch()
		}, ErrStale},
		"stale, admit": {StaleAdmit, func(h *harness, g *Guard) {
			h.clock.advance(2 * time.Second)
			g.watch()
		}, nil},
	}
	for name, tt := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(100)
			g := h.guard(t, WithInterval(100*time.Millisecond), WithStalePolicy(tt.policy))
			reserve(t, g, 100)
			ctx, cancel := newSignalCtx(t)
			defer cancel()

			result := make(chan error)
			go func() {
				_, err := g.Reserve(ctx, 60)
				result <- err
			}()
			<-ctx.waiting
			tt.change(h, g)
			err := <-result
			if tt.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.want)
			}
			assert.Zero(t, g.Stats().Rejections)
		})
	}
}

func TestReserveCancelledAfterWaitingIsOneRejection(t *testing.T) {
	t.Parallel()
	g := newHarness(100).guard(t)
	reserve(t, g, 100)
	ctx, cancel := newSignalCtx(t)

	result := make(chan error)
	go func() {
		_, err := g.Reserve(ctx, 60)
		result <- err
	}()
	<-ctx.waiting
	cancel()
	require.ErrorIs(t, <-result, context.Canceled)
	assert.Equal(t, uint64(1), g.Stats().Rejections)
}

func TestReserveLargeCancelledDuringItsFreshSample(t *testing.T) {
	t.Parallel()
	g := newHarness(1000).guard(t, WithLargeThreshold(10))
	waiting := make(chan struct{})
	g.seams.hooks.afterRequest = func() { close(waiting) }
	ctx, cancel := context.WithCancel(t.Context())

	result := make(chan error)
	go func() {
		_, err := g.Reserve(ctx, 10)
		result <- err
	}()
	<-waiting // the sampler is not running, so the fresh sample never comes
	cancel()
	require.ErrorIs(t, <-result, context.Canceled)
	assert.Zero(t, g.Stats().Rejections)
}

func TestReserveLargeThatDoesNotFitAsksOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t, WithLargeThreshold(10))
	reserve(t, g, 100)
	g.start()
	before := h.reads.calls()
	ctx, cancel := newSignalCtx(t)

	result := make(chan error)
	go func() {
		_, err := g.Reserve(ctx, 50)
		result <- err
	}()
	<-ctx.waiting
	// Done is first asked for by the wait for the fresh sample; the wait for room comes after it.
	require.Eventually(t, func() bool { return h.reads.calls() == before+1 }, 5*time.Second, time.Millisecond)
	for range 3 {
		g.wakeAllLocked() // a waiter woken without room tries again and asks for nothing
	}
	cancel()
	require.ErrorIs(t, <-result, context.Canceled)
	assert.Equal(t, before+1, h.reads.calls(), "one sample was asked for, and no more")
}

// TestReserveFairness puts one request for a tenth of the budget behind a steady stream of small ones:
// 2000 waiters of 10 bytes ask for twice the budget at every moment.
// Each sample is published once every granted small reservation was released,
// and the count starts when the large request is in line.
// The starting gate is that it is admitted within 10 published samples; the line gives at most 3.
func TestReserveFairness(t *testing.T) {
	t.Parallel()
	const (
		budget  = 10000
		small   = 10
		streams = 2 * budget / small
		large   = budget / 10
	)
	h := newHarness(budget)
	g := h.guard(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var wg sync.WaitGroup
	for range streams {
		wg.Go(func() {
			for ctx.Err() == nil {
				r, err := g.Reserve(ctx, small)
				if err != nil {
					return
				}
				r.Release()
			}
		})
	}
	// The large request must find the room used up, or it is admitted without ever waiting in line.
	require.Eventually(t, func() bool { return g.Available() < large }, 10*time.Second, time.Millisecond)
	admitted := make(chan struct{})
	go func() {
		if r, err := g.Reserve(ctx, large); err == nil {
			r.Release()
			close(admitted)
		}
	}()
	require.Eventually(t, func() bool { return g.inLine(large) }, 10*time.Second, time.Millisecond)

	isAdmitted := func() bool {
		select {
		case <-admitted:
			return true
		default:
			return false
		}
	}
	samples := 0
	for ; samples < 100 && !isAdmitted(); samples++ {
		// Everything held has been released, so the next sample gives the whole budget back.
		require.Eventually(t, func() bool {
			return isAdmitted() || g.pending.Load() == g.budget.Load()-g.Available()
		}, 10*time.Second, time.Millisecond)
		if isAdmitted() {
			break
		}
		require.NoError(t, g.sample())
	}
	cancel()
	wg.Wait()
	t.Logf("the large request was admitted after %d published samples", samples)
	assert.LessOrEqual(t, samples, 3)
}

// inLine reports whether a waiter for n bytes is in the line.
func (g *Guard) inLine(n int64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	return slices.ContainsFunc(g.queue, func(w *waiter) bool { return w.bytes == n })
}

// wakeAllLocked wakes every waiter as a published sample does, without a sample.
func (g *Guard) wakeAllLocked() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.wakeAll()
}

func TestFastPathAllocatesAndReadsNothing(t *testing.T) {
	h := newHarness(1 << 40)
	g := h.guard(t, WithLargeThreshold(1<<20))
	before := h.reads.calls()
	allocs := testing.AllocsPerRun(1000, func() {
		_ = g.Available()
		_ = g.Level()
		_ = g.CanAllocate(1 << 20)
		r, _ := g.TryReserve(1 << 20)
		r.Release()
		_, _ = g.TryReserve(1 << 50) // a rejection
	})
	assert.Zero(t, allocs)
	assert.Equal(t, before, h.reads.calls(), "the query path reads nothing")
}

func TestReserveCancellationAgainstAdmission(t *testing.T) {
	t.Parallel()
	for range 200 {
		h := newHarness(100)
		g := h.guard(t)
		held := reserve(t, g, 100)
		ctx, cancel := newSignalCtx(t)

		type result struct {
			r   Reservation
			err error
		}
		done := make(chan result)
		go func() {
			r, err := g.Reserve(ctx, 60)
			done <- result{r, err}
		}()
		<-ctx.waiting
		held.Release()
		go cancel()
		require.NoError(t, g.sample())
		res := <-done
		if res.err == nil {
			assert.Equal(t, int64(60), res.r.bytes, "a nil error comes with a live reservation")
			assert.Equal(t, int64(40), g.Available())
		} else {
			require.ErrorIs(t, res.err, context.Canceled)
			assert.Zero(t, res.r)
			assert.Equal(t, int64(100), g.Available(), "a cancelled call took nothing")
		}
	}
}

func TestReserveLargeWaitsThroughThreeSamples(t *testing.T) {
	t.Parallel()
	h := newHarness(100)
	g := h.guard(t, WithLargeThreshold(10))
	held := reserve(t, g, 100)
	g.start()
	before := h.reads.calls()
	ctx, cancel := newSignalCtx(t)
	defer cancel()

	result := make(chan error)
	go func() {
		_, err := g.Reserve(ctx, 50)
		result <- err
	}()
	<-ctx.waiting
	require.Eventually(t, func() bool { return h.reads.calls() == before+1 }, 5*time.Second, time.Millisecond)
	for i := range 3 {
		if i == 2 {
			held.Release()
		}
		g.request <- struct{}{} // a regular sample
		require.Eventually(t, func() bool { return h.reads.calls() == before+2+i }, 5*time.Second, time.Millisecond)
	}
	require.NoError(t, <-result)
	assert.Zero(t, g.Stats().Rejections)
}

func TestSamplerAndWatchdogRunOnTicks(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	s := h.seams()
	s.clock = realClock{}
	g, err := newGuard(s, "", []Option{WithInterval(time.Millisecond)})
	require.NoError(t, err)
	g.start()

	before := h.reads.calls()
	require.Eventually(t, func() bool { return h.reads.calls() >= before+5 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, StateHealthy, g.Stats().State)

	h.reads.set(func(f *fakeReads) { f.hostErr = errRead })
	require.Eventually(t, func() bool { return g.Stats().State == StateStale }, 5*time.Second, time.Millisecond,
		"the watchdog finds the failing sampler stale")
	h.reads.set(func(f *fakeReads) { f.hostErr = nil })
	require.Eventually(t, func() bool { return g.Stats().State == StateHealthy }, 5*time.Second, time.Millisecond)

	require.NoError(t, g.Close())
	stopped := h.reads.calls()
	for range 3 {
		g.wakeAllLocked() // nothing is left to sample
	}
	assert.Equal(t, stopped, h.reads.calls(), "Close stopped the sampler")
}
