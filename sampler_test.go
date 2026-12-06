package oomori

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup"
)

var errRead = errors.New("injected read failure")

func TestSampleEachFailedReadPublishesNothing(t *testing.T) {
	t.Parallel()
	failures := map[string]func(f *fakeReads, err error){
		"levels":     func(f *fakeReads, err error) { f.levelsErr = err },
		"host":       func(f *fakeReads, err error) { f.hostErr = err },
		"go runtime": func(f *fakeReads, err error) { f.rtErr = err },
	}
	for name, fail := range failures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			g := h.guard(t)
			r := reserve(t, g, 300)
			r.Release()
			before := g.lastSuccessAt()

			h.setHost(2000) // more room, which a failed sample must not publish
			h.reads.set(func(f *fakeReads) { fail(f, errRead) })
			h.clock.advance(time.Millisecond)
			require.ErrorIs(t, g.sample(), errRead)

			assert.Equal(t, int64(700), g.Available(), "the available amount does not rise")
			assert.Equal(t, int64(300), g.pending.Load(), "what the sample took goes back to pending")
			assert.Equal(t, before, g.lastSuccessAt(), "the time of the last success does not move")
			assert.Equal(t, StateDegraded, g.stateNow())
			st := g.Stats()
			assert.ErrorIs(t, st.LastError, errRead)
			assert.Equal(t, 1, st.Failures)

			h.reads.set(func(f *fakeReads) { fail(f, nil) })
			require.NoError(t, g.sample())
			assert.Equal(t, int64(2000), g.Available())
			assert.Equal(t, StateHealthy, g.stateNow())
			assert.Zero(t, g.Stats().Failures)
		})
	}
}

func TestStatsPendingCountsWhatARunningSampleTook(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t)
	gt := newGate()
	g.seams.hooks.beforePublish = gt.hook
	r := reserve(t, g, 300)
	r.Release()

	sampled := make(chan error)
	go func() { sampled <- g.sample() }()
	gt.wait()
	assert.Equal(t, int64(300), g.Stats().Pending, "taken by the sample and not yet given back")
	gt.open()
	require.NoError(t, <-sampled)
	assert.Zero(t, g.Stats().Pending)
}

func TestSampleSlowerThanStaleAgeIsDiscarded(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithInterval(100*time.Millisecond), WithStaleAge(time.Second))
	g.seams.hooks.beforePublish = func() { h.clock.advance(2 * time.Second) }
	before := g.lastSuccessAt()

	r := reserve(t, g, 400)
	r.Release()
	h.setHost(500)
	require.ErrorIs(t, g.sample(), errTooSlow)

	assert.Equal(t, int64(600), g.Available(), "readings that old are not published")
	assert.Equal(t, int64(400), g.pending.Load(), "what the sample took goes back to pending")
	assert.Equal(t, before, g.lastSuccessAt())
	assert.Equal(t, StateDegraded, g.stateNow(), "the guard does not turn healthy on it")
}

func TestNewTakesOneSampleBeforeItReturns(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	block := make(chan struct{})
	h.reads.block = block

	done := make(chan *Guard)
	go func() {
		g, err := newGuard(h.seams(), "", nil)
		assert.NoError(t, err)
		done <- g
	}()
	require.Eventually(t, func() bool { return h.reads.calls() == 1 }, 5*time.Second, time.Millisecond)
	select {
	case <-done:
		t.Fatal("New returned while its first sample was blocked")
	default:
	}
	close(block)
	g := <-done
	assert.Equal(t, StateHealthy, g.stateNow())
	require.NoError(t, g.Close())
}

func TestNewFailsOnAFailedFirstSample(t *testing.T) {
	t.Parallel()
	// A failed read of the machine, of the cgroup levels or of the Go runtime is not a mistake in a setting.
	fail := map[string]func(*fakeReads){
		"the machine":    func(f *fakeReads) { f.hostErr = errRead },
		"the levels":     func(f *fakeReads) { f.levelsErr = errRead },
		"the Go runtime": func(f *fakeReads) { f.rtErr = errRead },
	}
	for name, set := range fail {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			set(h.reads)
			_, err := newGuard(h.seams(), "", nil)
			require.ErrorIs(t, err, errRead)
			require.NotErrorIs(t, err, ErrInvalidConfig)
		})
	}
}

func TestNewDefaultsAndMargin(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g, err := newGuard(h.seams(), "", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })

	assert.Equal(t, defaultInterval, g.cfg.interval)
	assert.Equal(t, 10*defaultInterval, g.cfg.staleAge)
	assert.Equal(t, StaleReject, g.cfg.policy)
	assert.Zero(t, g.cfg.threshold)
	assert.Equal(t, int64(800), g.Available(), "a margin of 20% of the total")
}

func TestStatesStalledSamplerGoesStale(t *testing.T) {
	t.Parallel()
	for _, policy := range []StalePolicy{StaleReject, StaleAdmit} {
		t.Run(fmtPolicy(policy), func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			g := h.guard(t, WithInterval(100*time.Millisecond), WithStalePolicy(policy))

			h.clock.advance(time.Second)
			g.watch()
			assert.Equal(t, StateHealthy, g.stateNow(), "exactly the stale age is not yet stale")

			h.clock.advance(100 * time.Millisecond)
			g.watch()
			require.Equal(t, StateStale, g.stateNow())
			r, err := g.TryReserve(1)
			if policy == StaleReject {
				require.ErrorIs(t, err, ErrStale)
			} else {
				require.NoError(t, err)
				assert.Zero(t, r, "admitted without accounting")
				assert.Equal(t, int64(1000), g.Available())
			}

			require.NoError(t, g.sample())
			assert.Equal(t, StateHealthy, g.stateNow(), "a successful sample recovers the guard")
		})
	}
}

func TestStatesWatchdogHeldWhileASampleIsPublished(t *testing.T) {
	t.Parallel()
	for _, policy := range []StalePolicy{StaleReject, StaleAdmit} {
		t.Run(fmtPolicy(policy), func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			gt := newGate()
			g := h.guard(t, WithInterval(100*time.Millisecond), WithStalePolicy(policy))
			g.seams.hooks.beforeWatch = gt.hook

			h.clock.advance(2 * time.Second) // the watchdog would find the last success too old
			done := make(chan struct{})
			go func() { g.watch(); close(done) }()
			gt.wait()
			require.NoError(t, g.sample())
			gt.open()
			<-done
			assert.Equal(t, StateHealthy, g.stateNow())
		})
	}
}

func TestStatesCloseWhileTheSamplerIsHeld(t *testing.T) {
	t.Parallel()
	for name, took := range map[string]int64{"nothing taken": 0, "something taken": 250} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			gt := newGate()
			g := h.guard(t)
			g.seams.hooks.beforePublish = gt.hook
			if took > 0 {
				r := reserve(t, g, took)
				r.Release()
			}
			before, available := g.lastSuccessAt(), g.Available()
			meanwhile := reserve(t, g, 100)

			h.setHost(5000)
			sampled := make(chan error)
			go func() { sampled <- g.sample() }()
			gt.wait()
			closed := make(chan error)
			go func() { closed <- g.Close() }()
			require.Eventually(t, func() bool { return g.stateNow() == StateClosed }, 5*time.Second, time.Millisecond)
			meanwhile.Release()
			gt.open()
			require.ErrorIs(t, <-sampled, ErrClosed)
			require.NoError(t, <-closed)

			assert.Equal(t, available-100, g.Available())
			assert.Equal(t, before, g.lastSuccessAt())
			assert.Equal(t, took+100, g.pending.Load())
			assert.Equal(t, StateClosed, g.stateNow())
		})
	}
}

func TestStatesSampleHeldPastStaleAgeWhileWatchdogRuns(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	gt := newGate()
	g := h.guard(t, WithInterval(100*time.Millisecond))
	g.seams.hooks.beforePublish = gt.hook
	r := reserve(t, g, 300)
	r.Release()

	sampled := make(chan error)
	go func() { sampled <- g.sample() }()
	gt.wait()
	h.clock.advance(2 * time.Second)
	g.watch()
	require.Equal(t, StateStale, g.stateNow())
	gt.open()
	require.ErrorIs(t, <-sampled, errTooSlow)

	assert.Equal(t, StateStale, g.stateNow(), "the sample is discarded")
	assert.Equal(t, int64(300), g.pending.Load(), "what it took is pending again")
	assert.Equal(t, int64(700), g.Available())
}

func TestStatesRecoveryWithSmallerBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithInterval(100*time.Millisecond))
	live := reserve(t, g, 200)
	pending := reserve(t, g, 100)
	pending.Release()

	h.clock.advance(2 * time.Second)
	g.watch()
	require.Equal(t, StateStale, g.stateNow())

	// An observer that sees healthy must see the new amount, never the old one.
	var wrong []int64
	var looked, healthy atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			looked.Add(1)
			if g.stateNow() == StateHealthy {
				healthy.Add(1)
				if a := g.Available(); a != 400 {
					wrong = append(wrong, a)
				}
			}
		}
	})
	// The observer looks before the sample and after it, or the test would pass without having watched.
	require.Eventually(t, func() bool { return looked.Load() > 0 }, 5*time.Second, time.Millisecond)
	h.setHost(600)
	require.NoError(t, g.sample())
	require.Eventually(t, func() bool { return healthy.Load() > 0 }, 5*time.Second, time.Millisecond)
	close(stop)
	wg.Wait()

	assert.Empty(t, wrong)
	assert.Equal(t, int64(400), g.Available(), "the new budget minus what is still held")
	live.Release()
}

func TestStatesAdmitPolicyKeepsTheAccounts(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithInterval(100*time.Millisecond), WithStalePolicy(StaleAdmit))
	h.setHost(0)
	require.NoError(t, g.sample())
	require.Equal(t, int64(0), g.Available())

	h.clock.advance(2 * time.Second)
	g.watch()
	for range 3 {
		r, err := g.TryReserve(500)
		require.NoError(t, err)
		r.Release()
	}
	assert.Equal(t, int64(0), g.Available())
	assert.Zero(t, g.pending.Load(), "nothing was subtracted, so nothing comes back")

	h.setHost(900)
	require.NoError(t, g.sample())
	assert.Equal(t, int64(900), g.Available(), "the available amount equals the new budget")
}

func TestSampleGoRuntimeLayer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rt   goRuntime
		want int64
	}{
		{"no limit, no term", goRuntime{limit: 1<<63 - 1, total: 900}, 1000},
		{"room under the limit", goRuntime{limit: 600, total: 500, released: 100}, 200},
		{"released counts as free", goRuntime{limit: 600, total: 500, released: 450}, 550},
		{"usage above the limit", goRuntime{limit: 400, total: 500}, 0},
		{"limit above the host", goRuntime{limit: 5000, total: 100}, 1000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			h.reads.rt = tt.rt
			g := h.guard(t)
			assert.Equal(t, tt.want, g.Available())
		})
	}
}

func TestSampleCountsSpareMemory(t *testing.T) {
	t.Parallel()
	const unset = 1<<63 - 1
	tests := []struct {
		name string
		rt   goRuntime
		want int64
	}{
		{"free heap is not room without a limit", goRuntime{limit: unset, heapFree: 100}, 500},
		{"free heap is room where the Go runtime leaves less room", goRuntime{limit: 800, total: 400, heapFree: 300}, 700},
		{"free heap is not room where the kernel leaves less room", goRuntime{limit: 2000, total: 400, heapFree: 300}, 500},
		{"objects are not spare under a limit", goRuntime{limit: 2000, objects: 300}, 500},
		{"spare is capped at the total", goRuntime{limit: 2000, total: 1800, heapFree: 800}, 1000},
		{"the Go layer counts the objects as used", goRuntime{limit: 600, total: 500, objects: 300, heapFree: 50}, 150},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(1000)
			h.reads.available = 500
			h.reads.rt = tt.rt
			g := h.guard(t)
			assert.Equal(t, tt.want, g.Available())

			// The live heap and the count of collections never move the budget.
			h2 := newHarness(1000)
			h2.reads.available = 500
			h2.reads.rt = tt.rt
			h2.reads.rt.live, h2.reads.rt.cycles = tt.rt.objects+123, 9
			assert.Equal(t, tt.want, h2.guard(t).Available())
		})
	}
}

func TestSampleFollowsTheGoRuntimeLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t)
	for _, limit := range []uint64{700, 300, 900} {
		h.reads.set(func(f *fakeReads) { f.rt = goRuntime{limit: limit} })
		require.NoError(t, g.sample())
		assert.Equal(t, int64(limit), g.Available()) //nolint:gosec // a small test value
	}
}

func TestStatsReportsTheSample(t *testing.T) {
	t.Parallel()
	h := newHarness(8000)
	h.reads.levels = []cgroup.Reading{
		{Path: "/a/b", Limited: true, Limit: 3000, Usage: 1500, InactiveFile: 500},
		{Path: "/a", Limited: true, Limit: 4000, Usage: 3500},
	}
	g := h.guard(t, WithSafetyMargin(0.1))
	r := reserve(t, g, 100)
	r.Release()
	_, err := g.TryReserve(1 << 40)
	require.ErrorIs(t, err, ErrInsufficientMemory)

	st := g.Stats()
	assert.Equal(t, StateHealthy, st.State)
	assert.True(t, st.CgroupVisible)
	assert.Equal(t, "/a", st.Tightest, "the level with the least headroom, not the lowest limit")
	assert.Equal(t, uint64(3000), st.Total)
	assert.Equal(t, int64(500-300), st.Budget)
	assert.Equal(t, int64(100), st.Available)
	assert.Equal(t, int64(100), st.Held)
	assert.Equal(t, int64(100), st.Pending)
	assert.Equal(t, uint64(1), st.Rejections)
	require.Len(t, st.Cgroups, 2)
	assert.Equal(t, CgroupStats{Path: "/a/b", Limited: true, Limit: 3000, Usage: 1500, WorkingSet: 1000}, st.Cgroups[0])
}

func TestTightestCountsTheSpareMemory(t *testing.T) {
	t.Parallel()
	h := newHarness(8000)
	h.reads.levels = []cgroup.Reading{{Path: "/a", Limited: true, Limit: 1000, Usage: 900}}
	// The level has 100 of room and 180 with the spare 80; the Go runtime has 150, so it binds.
	h.reads.rt = goRuntime{limit: 2000, total: 1930, heapFree: 80}
	g := h.guard(t)

	st := g.Stats()
	assert.Equal(t, int64(150), st.Budget)
	assert.Equal(t, TightestGoRuntime, st.Tightest)
}

func fmtPolicy(p StalePolicy) string {
	if p == StaleAdmit {
		return "admit"
	}

	return "reject"
}

// closedLevels is fakeLevels that tells when the guard closed it.
type closedLevels struct {
	fakeLevels
	closed atomic.Bool
}

func (l *closedLevels) Close() error {
	l.closed.Store(true)

	return nil
}

// Close stops the workers it started and waits for them before it closes what they read through:
// a sample or a collection that is still running must not find its descriptors closed.
func TestCloseWaitsForItsWorkers(t *testing.T) {
	t.Parallel()
	tests := map[string]func(g *Guard, gt *gate){
		"the sampler is in a sample": func(g *Guard, gt *gate) {
			g.seams.hooks.beforePublish = gt.hook
			g.start()
			g.request <- struct{}{}
		},
		"a collection runs": func(g *Guard, gt *gate) {
			g.seams.freeOS = gt.hook
			g.start()
			g.freeReq <- struct{}{}
		},
	}
	for name, hold := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(1000)
				s := h.seams()
				levels := &closedLevels{fakeLevels: fakeLevels{h.reads}}
				s.levels = levels
				g, err := newGuard(s, "", []Option{WithSafetyMargin(0)})
				require.NoError(t, err)
				gt := newGate()
				hold(g, gt)
				gt.wait()

				closed := make(chan error, 1)
				go func() { closed <- g.Close() }()
				// Every goroutine is blocked now: the worker at the gate, and Close on the worker.
				synctest.Wait()
				require.Equal(t, StateClosed, g.stateNow())
				require.Empty(t, closed, "Close returned while a worker was still running")
				require.False(t, levels.closed.Load(), "the levels were closed under a running worker")
				_, err = g.TryReserve(1)
				require.ErrorIs(t, err, ErrClosed, "requests are rejected while Close waits")

				gt.open()
				require.NoError(t, <-closed)
				assert.True(t, levels.closed.Load())
			})
		})
	}
}

// What was released is pending until a sample gives it back.
// While samples take it and put it back, Stats finds it once: never twice, and never gone.
func TestStatsPendingWhileSamplesTakeIt(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t)
	r := reserve(t, g, 300)
	r.Release()
	h.reads.set(func(f *fakeReads) { f.hostErr = errRead })

	stop := make(chan struct{})
	var sampler sync.WaitGroup
	sampler.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				_ = g.sample()
			}
		}
	})
	for range 20000 {
		if got := g.Stats().Pending; got != 300 {
			close(stop)
			sampler.Wait()
			t.Fatalf("Stats reported %d pending while a sample took the 300 released", got)
		}
	}
	close(stop)
	sampler.Wait()
}

// Work that is still asked for when the guard closes is not begun: no read of the kernel and no collection.
func TestCloseStartsNoWork(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(1000)
		g, err := newGuard(h.seams(), "", []Option{WithSafetyMargin(0)})
		require.NoError(t, err)
		var collected atomic.Bool
		g.seams.freeOS = func() { collected.Store(true) }
		g.start()
		synctest.Wait()
		reads := h.reads.calls()

		// Closed, as Close leaves the state before it stops the workers, with a sample and a collection asked for.
		g.mu.Lock()
		g.state.Store(int32(StateClosed))
		g.mu.Unlock()
		g.request <- struct{}{}
		g.freeReq <- struct{}{}
		synctest.Wait()

		assert.Equal(t, reads, h.reads.calls(), "no sample began")
		assert.False(t, collected.Load(), "no collection began")
		require.NoError(t, g.Close())
	})
}

// failingLevels is fakeLevels whose Close fails.
type failingLevels struct {
	fakeLevels
	err error
}

func (l failingLevels) Close() error { return l.err }

// The first Close reports a kept descriptor that failed to close; a second call does nothing and reports nothing.
func TestCloseReportsWhatFailedToCloseOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	s := h.seams()
	failed := errors.New("close failed")
	s.levels = failingLevels{fakeLevels: fakeLevels{h.reads}, err: failed}
	g, err := newGuard(s, "", nil)
	require.NoError(t, err)

	require.ErrorIs(t, g.Close(), failed)
	require.NoError(t, g.Close())
	assert.Equal(t, StateClosed, g.stateNow())
}
