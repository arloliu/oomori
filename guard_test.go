package oomori

import (
	"math"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestGuard returns a guard on which one sample with the given budget was published.
func newTestGuard(budget int64) *guard {
	g := &guard{}
	g.publish(budget, g.takePending())

	return g
}

// sample takes a whole successful sample that saw the given budget.
func sample(g *guard, budget int64) {
	g.publish(budget, g.takePending())
}

func reserve(t *testing.T, g *guard, n int64) Reservation {
	t.Helper()
	r, ok := g.reserveRoom(n)
	require.True(t, ok, "reserve %d with %d available", n, g.available.Load())

	return r
}

func TestReserveSubtractsAndRejects(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)

	r := reserve(t, g, 80)
	assert.Equal(t, int64(20), g.available.Load())
	assert.Equal(t, int64(80), r.bytes)

	_, ok := g.reserveRoom(21)
	assert.False(t, ok, "a request larger than the room left is rejected")
	assert.Equal(t, int64(20), g.available.Load(), "a rejection changes nothing")

	reserve(t, g, 20)
	assert.Equal(t, int64(0), g.available.Load())
}

func TestReserveSampleBetweenLoadAndSwap(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)

	seen := g.available.Load()
	sample(g, 60) // the budget fell after the caller loaded the amount
	fits, swapped := g.reserveAgainst(seen, 80)
	assert.True(t, fits)
	assert.False(t, swapped, "the swap must lose against the published sample")

	_, ok := g.reserveRoom(80)
	assert.False(t, ok, "the retry is judged against the new budget")
	reserve(t, g, 60)
	assert.Equal(t, int64(0), g.available.Load())
}

func TestReserveCompetingAttempts(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)

	seenA, seenB := g.available.Load(), g.available.Load()
	_, swappedA := g.reserveAgainst(seenA, 80)
	require.True(t, swappedA)
	_, swappedB := g.reserveAgainst(seenB, 80)
	assert.False(t, swappedB, "the second swap against the same room loses")

	_, ok := g.reserveRoom(80)
	assert.False(t, ok)
	assert.Equal(t, int64(20), g.available.Load())
}

func TestReserveConcurrentNeverOveradmits(t *testing.T) {
	t.Parallel()
	const (
		budget  = 1000
		workers = 64
		size    = 7
	)
	g := newTestGuard(budget)

	start := make(chan struct{})
	admitted := make([]int64, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			for {
				if _, ok := g.reserveRoom(size); !ok {
					return
				}
				admitted[i] += size
			}
		})
	}
	close(start)
	wg.Wait()

	var sum int64
	for _, a := range admitted {
		sum += a
	}
	assert.Equal(t, int64(budget/size*size), sum, "everything that fits is admitted, and no more")
	assert.Equal(t, budget-sum, g.available.Load())
}

func TestPublishRacingReserversLosesNoUpdate(t *testing.T) {
	t.Parallel()
	const (
		workers  = 64
		attempts = 200
		samples  = 500
		final    = 1 << 20
	)
	g := newTestGuard(final)

	start := make(chan struct{})
	admitted := make([]int64, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			<-start
			for range attempts {
				if _, ok := g.reserveRoom(1); ok {
					admitted[i]++
				}
			}
		})
	}
	wg.Go(func() {
		<-start
		for i := range samples {
			sample(g, final+int64(i%2)*1000)
		}
		sample(g, final)
	})
	close(start)
	wg.Wait()

	var sum int64
	for _, a := range admitted {
		sum += a
	}
	assert.Equal(t, final-sum, g.available.Load(), "a publish and a reservation never overwrite each other")
}

func TestReleaseZeroAndTwice(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)

	var zero Reservation
	zero.Release()
	assert.Equal(t, int64(0), g.pending.Load())

	r := reserve(t, g, 30)
	r.Release()
	r.Release()
	assert.Equal(t, int64(30), g.pending.Load(), "a second release of one variable does nothing")
}

func TestReleaseHeldUnallocatedStaysHeld(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	reserve(t, g, 80)

	for range 3 {
		sample(g, 100) // not allocated: the kernel sees nothing
		assert.Equal(t, int64(20), g.available.Load())
	}
}

func TestReleaseComesBackOnlyThroughASample(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	r := reserve(t, g, 80)
	r.Release() // released before it was ever written

	assert.Equal(t, int64(20), g.available.Load(), "a release gives nothing back at once")
	_, ok := g.reserveRoom(80)
	assert.False(t, ok)

	sample(g, 100)
	assert.Equal(t, int64(100), g.available.Load(), "the sample that began after the release gives it back")
}

func TestReleaseLandsInTheRightSample(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	before := reserve(t, g, 30)
	after := reserve(t, g, 50)

	before.Release()
	took := g.takePending()
	after.Release()
	g.publish(100, took)
	assert.Equal(t, int64(50), g.available.Load(), "only the release before the sample began comes back")
	assert.Equal(t, int64(50), g.pending.Load())

	sample(g, 100)
	assert.Equal(t, int64(100), g.available.Load())
	assert.Equal(t, int64(0), g.pending.Load())
}

func TestReleaseFailedSampleGivesNothingBack(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	r := reserve(t, g, 80)
	r.Release()

	g.giveBack(g.takePending())
	assert.Equal(t, int64(20), g.available.Load())
	assert.Equal(t, int64(80), g.pending.Load(), "a failed sample puts back what it took")

	sample(g, 100)
	assert.Equal(t, int64(100), g.available.Load())
}

func TestReleaseFilledBetweenSamplesFallsOnce(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	r := reserve(t, g, 80)
	// filled, so the kernel charges the 80, and released before the next sample
	r.Release()

	sample(g, 20)
	assert.Equal(t, int64(20), g.available.Load(), "the 80 is counted once, in usage")
	_, ok := g.reserveRoom(80)
	assert.False(t, ok)
}

func TestReleaseFilledBeforeSampleReleasedDuringIt(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	r := reserve(t, g, 80)
	// filled before the sample begins
	took := g.takePending()
	r.Release()
	g.publish(20, took)
	assert.Equal(t, int64(-60), g.available.Load(), "the 80 is counted twice: in usage and held")

	sample(g, 20)
	assert.Equal(t, int64(20), g.available.Load(), "the next sample gives the 80 back")
}

func TestReleaseFilledAcrossSamplesThenFailedSample(t *testing.T) {
	t.Parallel()
	g := newTestGuard(100)
	r := reserve(t, g, 80)

	sample(g, 60) // 40 written
	sample(g, 20) // all 80 written
	assert.Equal(t, int64(-60), g.available.Load())

	took := g.takePending()
	r.Release() // while the sample is in flight
	g.publish(20, took)
	assert.Equal(t, int64(-60), g.available.Load())

	g.giveBack(g.takePending()) // the next sample fails
	assert.Equal(t, int64(-60), g.available.Load(), "the amount stays held")

	sample(g, 20)
	assert.Equal(t, int64(20), g.available.Load(), "a successful sample that began after the release gives it back")
}

func TestReserveAndReleaseAllocateNothing(t *testing.T) {
	g := newTestGuard(1 << 40)
	allocs := testing.AllocsPerRun(1000, func() {
		r, _ := g.reserveRoom(1)
		r.Release()
	})
	assert.Zero(t, allocs)
}

// A guard with a host reader and no cgroup levels, as on Windows and macOS.
func TestGuardWithoutCgroups(t *testing.T) {
	t.Parallel()
	reads := &fakeReads{total: 16 * gib, available: 10 * gib, rt: goRuntime{limit: math.MaxInt64}}
	g, err := newGuard(seams{host: reads.host, runtime: reads.runtime, clock: &fakeClock{}}, "8Gi",
		[]Option{WithSafetyMargin(0.125)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })

	st := g.Stats()
	assert.Equal(t, StateHealthy, st.State)
	assert.False(t, st.CgroupVisible)
	assert.Equal(t, uint64(8*gib), st.Total)
	assert.Equal(t, "bound", st.Tightest)
	assert.Equal(t, int64(gib), g.Available(), "the 2 GiB left under the bound, less an eighth of 8 GiB")
}
