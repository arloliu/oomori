package oomori

import (
	"math/rand/v2"
	"time"

	"github.com/arloliu/oomori/internal/cgroup"
)

// seams are everything a guard asks of the platform, so that tests can put fakes behind each.
type seams struct {
	// levels reads the cgroup levels, and is nil on a platform without cgroups.
	levels levelReader
	// host reads the memory of the machine, and is nil on a platform without support:
	// the guard then runs in the unsupported mode.
	host    hostReader
	runtime runtimeReader
	clock   clock
	// freeOS returns free memory to the system: debug.FreeOSMemory, or a fake in a test.
	freeOS func()
	// freeRuntime reads the Go runtime around a call of freeOS; it is apart from runtime, which only the sampler calls.
	freeRuntime runtimeReader
	// jitter draws, in [0, 1), the part of half the net's wait that is added to it,
	// so the processes of a pod do not call together; nil adds nothing.
	jitter func() float64
	// hooks hold a goroutine between two steps in a test, and are nil otherwise.
	hooks hooks
}

// levelReader reads the cgroup levels for one sample.
// Only the sampler calls it, and never two calls at once.
type levelReader interface {
	// read returns the readings of the visible levels that have memory files,
	// and whether any level is visible.
	// A new resolution it made is kept aside until commit or abort.
	read() ([]cgroup.Reading, bool, error)
	// commit installs what the last read resolved, once its sample was published.
	commit()
	// abort drops what the last read resolved, when its sample was not published.
	abort()
	// close drops everything that is kept.
	close() error
}

// clock is the time a guard reads and the ticks its two goroutines wake on.
type clock interface {
	now() time.Time
	ticker(d time.Duration) (ticks <-chan time.Time, stop func())
}

// hooks are the points at which a test holds the sampler or the watchdog.
type hooks struct {
	// beforePublish runs after a sample's reads and before it takes the mutex.
	beforePublish func()
	// beforeWatch runs when the watchdog woke and before it takes the mutex.
	beforeWatch func()
	// afterRequest runs, under the mutex, once a reservation asked for a fresh sample.
	afterRequest func()
}

type realClock struct{}

var _ clock = realClock{}

func (realClock) now() time.Time { return time.Now() }

func (realClock) ticker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)

	return t.C, t.Stop
}

func run(hook func()) {
	if hook != nil {
		hook()
	}
}

// newJitter returns the draw of a real guard.
func newJitter() func() float64 {
	return rand.Float64 //nolint:gosec // a spread of the calls, not a secret
}
