package oomori

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup"
)

// fakeClock is a clock a test moves by hand; its tickers never fire, so the test drives every sample.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (*fakeClock) ticker(time.Duration) (<-chan time.Time, func()) { return nil, func() {} }

// fakeReads are the readings of the host, the Go runtime and the cgroup levels that a test sets.
type fakeReads struct {
	mu        sync.Mutex
	total     uint64
	available uint64
	hostErr   error
	rt        goRuntime
	rtErr     error
	levels    []cgroup.Reading
	levelsErr error
	// hostCalls counts the samples that reached the host.
	hostCalls int
	// block, when set, holds each read of the host until it is closed.
	block chan struct{}
}

func (f *fakeReads) host() (total, available uint64, err error) {
	f.mu.Lock()
	f.hostCalls++
	block := f.block
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.total, f.available, f.hostErr
}

func (f *fakeReads) runtime() (goRuntime, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.rt, f.rtErr
}

func (f *fakeReads) set(fn func(f *fakeReads)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeReads) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.hostCalls
}

// fakeLevels is a cgroup.LevelReader that returns what fakeReads holds.
type fakeLevels struct{ f *fakeReads }

func (l fakeLevels) Read() ([]cgroup.Reading, bool, error) {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()

	return l.f.levels, len(l.f.levels) > 0, l.f.levelsErr
}

func (fakeLevels) Commit()      {}
func (fakeLevels) Abort()       {}
func (fakeLevels) Close() error { return nil }

// harness is a guard on fakes: a host of the given memory, all of it available, and GOMEMLIMIT unset.
type harness struct {
	clock *fakeClock
	reads *fakeReads
}

func newHarness(host uint64) *harness {
	return &harness{
		clock: &fakeClock{t: time.Unix(1000, 0)},
		reads: &fakeReads{total: host, available: host, rt: goRuntime{limit: math.MaxInt64}},
	}
}

func (h *harness) seams() seams {
	return seams{
		levels:  fakeLevels{h.reads},
		host:    h.reads.host,
		runtime: h.reads.runtime,
		clock:   h.clock,

		freeRuntime: h.reads.runtime,
	}
}

// guard creates a guard with no safety margin unless an option sets one, and closes it at the end of the test.
// Neither the sampler nor the watchdog runs: the test calls sample and watch.
func (h *harness) guard(t *testing.T, opts ...Option) *Guard {
	t.Helper()
	g, err := newGuard(h.seams(), "", append([]Option{WithSafetyMargin(0)}, opts...))
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })

	return g
}

// setHost sets the memory available on the host, which is the budget of a guard without a margin.
func (h *harness) setHost(available uint64) {
	h.reads.set(func(f *fakeReads) { f.available = available })
}

// gate holds a goroutine at a hook until the test lets it go.
type gate struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newGate() *gate {
	return &gate{entered: make(chan struct{}), release: make(chan struct{})}
}

// hook is the hook function: the first call signals and waits, later calls pass.
func (gt *gate) hook() {
	first := false
	gt.once.Do(func() { first = true })
	if !first {
		return
	}
	close(gt.entered)
	<-gt.release
}

func (gt *gate) wait() { <-gt.entered }

func (gt *gate) open() { close(gt.release) }

func (g *Guard) stateNow() State { return State(g.state.Load()) }

func (g *Guard) lastSuccessAt() time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.lastSuccess
}
