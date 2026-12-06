package oomori

import (
	"context"
	"errors"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// The states of a guard.
const (
	// StateHealthy means the last sample succeeded.
	StateHealthy State = iota
	// StateDegraded means the last sample failed and the last success is recent enough.
	// Queries are answered from an available amount that only falls: nothing released comes back.
	StateDegraded
	// StateStale means the last successful sample began longer ago than the stale age.
	// Requests are rejected with ErrStale, or admitted without accounting under StaleAdmit.
	StateStale
	// StateClosed means Close was called; every request is rejected with ErrClosed.
	StateClosed
	// StateUnsupported means the platform is not supported: no sampler runs and every request is admitted.
	StateUnsupported
)

// The errors of a request.
var (
	// ErrInsufficientMemory is returned for a request that does not fit in the available amount.
	ErrInsufficientMemory = errors.New("oomori: insufficient memory")
	// ErrInvalidSize is returned for a negative size.
	ErrInvalidSize = errors.New("oomori: negative size")
	// ErrStale is returned while no sample has succeeded for longer than the stale age, under StaleReject;
	// Reclaim returns it under either policy.
	ErrStale = errors.New("oomori: no successful sample for longer than the stale age")
	// ErrClosed is returned once the guard was closed.
	ErrClosed = errors.New("oomori: guard closed")
)

// ErrInvalidConfig is returned by New, TotalMemory and AvailableMemory for a setting that is not valid:
// an option, or the value of OOMORI_MEMORY_LIMIT.
// A failed read of the memory is not one, so a program that runs on when New fails can still stop on a mistake.
var ErrInvalidConfig = errors.New("oomori: invalid configuration")

var (
	// errTooSlow is the error of a sample that completed more than the stale age after it began.
	errTooSlow = errors.New("oomori: the sample took longer than the stale age")
	// errCancelled is returned by waitFresh when its caller gave up.
	errCancelled = errors.New("oomori: the wait was cancelled")
)

// linePad keeps the fields on its two sides on different cache lines:
// 128 bytes is the line of arm64 as the Go runtime pads for it, and two lines of amd64.
type linePad [128]byte

// State is the state of a guard; see the State constants.
type State int32

// Reservation is an amount taken from the available amount, from its reservation until it is released.
// It is a value, so that TryReserve allocates nothing.
// Its zero value is valid and releases nothing.
// It has one owner at a time; releasing one variable from two goroutines at once, or two copies, is a caller's error.
type Reservation struct {
	g     *Guard
	bytes int64
}

// Guard answers whether an allocation fits, from an available amount that a background sampler keeps current.
//
// Available, CanAllocate, Level and TryReserve load atomic values and nothing else:
// no file read, no system call, no lock and no allocation.
// Only Reserve and Reclaim wait, and every wait of theirs ends with its context.
// The guard lowers the chance of an out-of-memory kill; it does not rule one out.
//
// New and Unlimited create one; the zero value is not a guard, and a Guard must not be copied.
// Its methods are safe to call from several goroutines at once.
// Code that wants to put another in its place, such as a test of what a program does on a refusal,
// declares an interface of the methods it calls: a *Guard satisfies it, and so does the test's own type.
//
// The available amount is the budget minus what is held.
// A reservation subtracts from it at once;
// a release goes to pending, and only a published sample that took it gives it back.
// So an amount stays held from its reservation until a sample that began after its release is published.
type Guard struct {
	// available is the budget minus what is held, and can be negative.
	available atomic.Int64
	// pending is what was released and not yet taken by a sample.
	pending atomic.Int64
	// budget is the budget of the last published sample.
	// Only the sampler writes it.
	budget     atomic.Int64
	state      atomic.Int32
	rejections atomic.Uint64
	// freeCalls counts the calls to return memory that ended, and freeHelped those that helped.
	freeCalls  atomic.Uint64
	freeHelped atomic.Uint64
	// queued is the length of queue, so a Reserve that finds the line empty can try the room without mu.
	queued atomic.Int32
	// inFlight is what the running sample took from pending, until it is published or given back.
	inFlight atomic.Int64

	// The atomic values above share a cache line or two with the available amount, which every reservation writes.
	// A query that loads the available amount needs that line whatever is beside it.
	// Level does not: the pad keeps what it loads off that line, wherever the allocator puts the guard,
	// so reservations on other processors do not slow it.
	_ linePad
	// level is the pressure level of the last published sample.
	// Only the sampler writes it.
	level atomic.Int32

	cfg   config
	seams seams

	// mu is taken by the three writers of the state, the sampler, the watchdog and Close,
	// for the few instructions of a change, and never while a file is read.
	mu sync.Mutex
	// The fields below are guarded by mu.
	lastSuccess time.Time
	lastErr     error
	failures    int
	last        sampled
	// started and ended count the samples begun and finished; one sampler runs them in order.
	started, ended uint64
	// covered is how many calls to return memory had ended when the last published sample began:
	// a Reclaim that waited for one of them has its sample.
	covered uint64
	// wake is closed to wake every caller that waits for a fresh sample, and nil while none waits; see wakeChan.
	wake chan struct{}
	// queue is the line of the calls to Reserve that wait for room, the first in front.
	queue []*waiter
	// head is the first waiter in line at the last publish, and headWaits the publishes it waited through.
	head      *waiter
	headWaits int
	// freeing is true from the moment a call to return memory is asked for until it has ended,
	// and freeRunning only while it runs.
	freeing, freeRunning bool
	// owed is true when a Reclaim was refused a collection, until the next call begins.
	owed bool
	// freeAsked is true when a Reclaim waits for the call asked for, until that call begins.
	freeAsked bool
	// lastAsked is when the last call made for a Reclaim ended, and askedCall how long it took:
	// one that a Reclaim waited for, or one the guard made up for a Reclaim it had refused.
	lastAsked time.Time
	askedCall time.Duration
	// freeNet is true when the call asked for or running was asked for by the net of watchRoom alone.
	freeNet bool
	// lastFree is when the last call to return memory ended and lastCall how long it took;
	// the next waits the gap after it, as gap says.
	lastFree time.Time
	lastCall time.Duration
	// freeGap is what the calls have grown the gap to, as freeOnce says, and 0 before any
	// and once there has been no call and no short sample, as lastShort says, for as long as it is.
	freeGap time.Duration
	// lastShort is when the last sample was published that found the room short of the estimate of the garbage,
	// or the first waiter in line two publishes there.
	lastShort time.Time
	// netGap is how long the net waits after calls of its own, and 0 before any and once the room is not short.
	netGap time.Duration
	// netShare is the part of half the net's wait that is added to it, in [0, 1), drawn for each collection seen.
	netShare float64
	// cycles is the count of collections at the last sample, and cycleAt when a sample first saw it.
	cycles  uint64
	cycleAt time.Time

	// request asks the sampler for a fresh sample; it holds one request, which every waiter shares.
	request chan struct{}
	// freeReq asks for memory to be returned to the system; it holds one request.
	freeReq   chan struct{}
	stop      chan struct{}
	done      sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// New creates a guard, takes one sample and starts the sampler.
//
// Each guard keeps its own account: two guards in one process do not see each other's reservations,
// so both can admit against the same room.
// Create one guard and share it.
//
// It reads OOMORI_MEMORY_LIMIT once; the least of that bound and the bounds of the options applies.
// On a platform without support it validates the options and the environment as everywhere,
// then succeeds in the unsupported mode and starts no sampler.
// It takes no context: a read of a kernel file cannot be interrupted,
// so a caller who needs a deadline calls New in a goroutine of its own.
//
// Returns:
//   - *Guard: a guard whose first sample succeeded; the caller closes it
//   - error: ErrInvalidConfig for an invalid option or a bound that is not a size from 1 to 2^60 bytes,
//     or a failed resolution or first sample, such as cgroup v1 with memory.use_hierarchy of 0
func New(opts ...Option) (*Guard, error) {
	g, err := newGuard(platform(), os.Getenv(envLimit), opts)
	if err != nil {
		return nil, err
	}
	if State(g.state.Load()) != StateUnsupported {
		g.start()
	}

	return g, nil
}

// Unlimited returns a guard that admits every request: for a caller that runs on when New fails, and for tests.
//
// It is the guard of a platform without support: nothing is read, no sampler runs,
// Stats reports StateUnsupported, and Available is the largest int64.
// A reservation it admits is the zero value, so releasing one does nothing.
// After Close it rejects with ErrClosed, as any guard does.
func Unlimited() *Guard {
	g, err := newGuard(seams{}, "", nil)
	if err != nil {
		// No option and no variable: the defaults are always valid.
		panic(err)
	}

	return g
}

// newGuard creates a guard on the given seams and takes its first sample, without starting the sampler or the watchdog.
// The caller starts it, so a test can drive the sampler and the watchdog itself.
func newGuard(s seams, env string, opts []Option) (*Guard, error) {
	cfg, err := configure(env, opts)
	if err != nil {
		return nil, err
	}
	g := &Guard{
		cfg: cfg, seams: s,
		request: make(chan struct{}, 1), freeReq: make(chan struct{}, 1), stop: make(chan struct{}),
	}
	if s.host == nil {
		g.state.Store(int32(StateUnsupported))
		g.available.Store(math.MaxInt64)

		return g, nil
	}
	if err := g.sample(); err != nil {
		if s.levels != nil {
			_ = s.levels.Close()
		}

		return nil, err
	}

	return g, nil
}

// Available returns the available amount in bytes, in every state; it can be negative.
func (g *Guard) Available() int64 {
	return g.available.Load()
}

// CanAllocate reports whether TryReserve would admit bytes now, by its checks in its order,
// without reserving and without waiting.
// It is not counted as a rejection.
func (g *Guard) CanAllocate(bytes int64) bool {
	if bytes < 0 {
		return false
	}
	if decided, err := g.decided(); decided {
		return err == nil
	}

	return bytes == 0 || g.available.Load() >= bytes
}

// TryReserve subtracts bytes from the available amount when they fit.
//
// The checks are made in this order: a negative size, closed, stale, a size of 0, and whether the size fits.
// It never waits: the fresh sample for a large size is Reserve's, which a context can end.
//
// Returns:
//   - Reservation: live when admitted, and zero for a size of 0, while stale under StaleAdmit and when unsupported
//   - error: ErrInvalidSize, ErrClosed, ErrStale or ErrInsufficientMemory, the last counted as one rejection
func (g *Guard) TryReserve(bytes int64) (Reservation, error) {
	if bytes < 0 {
		return Reservation{}, ErrInvalidSize
	}
	if decided, err := g.decided(); decided {
		return Reservation{}, err
	}
	if bytes == 0 {
		return Reservation{}, nil
	}
	if r, ok := g.reserveRoom(bytes); ok {
		return r, nil
	}
	g.rejections.Add(1)

	return Reservation{}, ErrInsufficientMemory
}

// Reserve is TryReserve that waits for room until ctx is done.
//
// After the size, closed and ErrStale, a context that is already done returns its error.
// From the large threshold on it first asks for a fresh sample and waits for it, then checks the state again.
// A request that does not fit joins a line of the calls to Reserve that wait.
// Each published sample hands the room it gives back to the line in order before any other caller sees it,
// because released room comes back only on a published sample.
// A later Reserve does not pass an earlier one that waits, but TryReserve is not held back by the line.
// A request larger than the whole budget is passed over, so it cannot hold the line.
// Every wait ends when ctx is done, and on a change to stale or closed.
// Where the room comes only from a collection, the guard asks for one for the first in line,
// at a gap that doubles while memory stays short, up to 30 seconds or what WithMaxFreeGap sets,
// and that is never under 20 times as long as the last collection took: a waiter may wait that long,
// and until ctx is done when its request never fits.
//
// Returns:
//   - Reservation: as TryReserve; a nil error always comes with a live or a zero Reservation
//   - error: the errors of TryReserve but ErrInsufficientMemory, or the context's error;
//     the context's error after a wait for room counts as one rejection
func (g *Guard) Reserve(ctx context.Context, bytes int64) (Reservation, error) {
	if bytes < 0 {
		return Reservation{}, ErrInvalidSize
	}
	decided, err := g.decided()
	if decided && err != nil {
		return Reservation{}, err
	}
	if err := ctx.Err(); err != nil {
		return Reservation{}, err
	}
	if decided || bytes == 0 {
		return Reservation{}, nil
	}
	if g.large(bytes) {
		if err := g.waitFresh(ctx.Done()); err != nil {
			return Reservation{}, ctx.Err()
		}
		if decided, err := g.decided(); decided {
			return Reservation{}, err
		}
	}
	if g.queued.Load() == 0 {
		if r, ok := g.reserveRoom(bytes); ok {
			return r, nil
		}
	}

	g.mu.Lock()
	// The state is written under mu, so a waiter that joins the line here cannot miss a change to stale or closed.
	if decided, err := g.decided(); decided {
		g.mu.Unlock()

		return Reservation{}, err
	}
	w := g.enqueue(bytes)
	g.serveRoom()
	g.mu.Unlock()

	select {
	case <-w.done:
	case <-ctx.Done():
		g.mu.Lock()
		if !w.decided {
			g.dequeue(w)
			g.mu.Unlock()
			g.rejections.Add(1)

			return Reservation{}, ctx.Err()
		}
		g.mu.Unlock()
	}

	return w.result(g)
}

// Close sets the state to closed, wakes every waiter, stops the sampler and the watchdog and waits for them.
// Requests are then rejected with ErrClosed.
// A second call does nothing, and concurrent calls are safe.
// It takes no context: it returns once the sampler has, so no goroutine outlives it.
//
// Returns:
//   - error: from the first call, a kept descriptor that failed to close
func (g *Guard) Close() error {
	first := false
	g.closeOnce.Do(func() {
		first = true
		g.mu.Lock()
		g.state.Store(int32(StateClosed))
		g.drain(ErrClosed)
		g.wakeAll()
		g.mu.Unlock()

		close(g.stop)
		g.done.Wait()
		if g.seams.levels != nil {
			g.closeErr = g.seams.levels.Close()
		}
	})
	if first {
		return g.closeErr
	}

	return nil
}

// Release hands the amount to the guard, which gives it back on a sample that began after the release.
// A second call on the same variable does nothing.
// It works in every state, after Close too.
func (r *Reservation) Release() {
	if r.bytes == 0 {
		return
	}
	r.g.pending.Add(r.bytes)
	r.g, r.bytes = nil, 0
}

// decided returns the answer the state gives before the size is looked at.
//
// Returns:
//   - bool: true when the state decides the request
//   - error: ErrClosed, ErrStale under StaleReject, and nil where the request is admitted without accounting
func (g *Guard) decided() (bool, error) {
	switch State(g.state.Load()) {
	case StateClosed:
		return true, ErrClosed
	case StateStale:
		if g.cfg.policy == StaleReject {
			return true, ErrStale
		}

		return true, nil
	case StateUnsupported:
		return true, nil
	case StateHealthy, StateDegraded:
		return false, nil
	}

	return false, nil
}

// large reports whether a reservation of bytes first waits for a fresh sample.
func (g *Guard) large(bytes int64) bool {
	return g.cfg.threshold > 0 && bytes >= g.cfg.threshold
}

// reserveRoom subtracts n from the available amount when n fits, in one compare-and-swap.
// The caller passes n > 0; the checks of size and state are made before it.
func (g *Guard) reserveRoom(n int64) (Reservation, bool) {
	for {
		fits, swapped := g.reserveAgainst(g.available.Load(), n)
		if !fits {
			return Reservation{}, false
		}
		if swapped {
			return Reservation{g: g, bytes: n}, true
		}
	}
}

// reserveAgainst makes one attempt of reserveRoom against the available amount seen.
// The swap loses when the amount changed since it was seen, and the caller then loads it again.
func (g *Guard) reserveAgainst(seen, n int64) (fits, swapped bool) {
	if seen < n {
		return false, false
	}

	return true, g.available.CompareAndSwap(seen, seen-n)
}

// waitFresh asks the sampler for a sample that begins after the call, and waits until it ends,
// the state becomes stale or closed, or cancel is closed.
//
// Returns:
//   - error: errCancelled when cancel was closed first
func (g *Guard) waitFresh(cancel <-chan struct{}) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	target := g.started + 1
	select {
	case g.request <- struct{}{}:
	default:
	}
	run(g.seams.hooks.afterRequest)
	for g.ended < target {
		if s := State(g.state.Load()); s == StateStale || s == StateClosed {
			return nil
		}
		wake := g.wakeChan()
		g.mu.Unlock()
		select {
		case <-wake:
		case <-cancel:
			g.mu.Lock()

			return errCancelled
		}
		g.mu.Lock()
	}

	return nil
}

// wakeChan returns the channel that the next wakeAll closes; the caller holds mu.
// It is made for the first caller that waits, so a sample that nobody waits for allocates none.
func (g *Guard) wakeChan() <-chan struct{} {
	if g.wake == nil {
		g.wake = make(chan struct{})
	}

	return g.wake
}

// wakeAll wakes every waiter; the caller holds mu.
func (g *Guard) wakeAll() {
	if g.wake != nil {
		close(g.wake)
		g.wake = nil
	}
}
