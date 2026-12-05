package oomori

import (
	"math/rand/v2"
	"runtime/debug"
	"time"

	"github.com/arloliu/oomori/internal/cgroup"
	"github.com/arloliu/oomori/internal/hostmem"
)

// seams are everything a guard asks of the platform, so that tests can put fakes behind each.
type seams struct {
	// levels reads the cgroup levels, and is nil on a platform without cgroups.
	levels cgroup.LevelReader
	// host reads the memory of the machine, and is nil on a platform without support:
	// the guard then runs in the unsupported mode.
	host    hostmem.Reader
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

// platform returns the seams of the running system:
// the cgroup levels where it has cgroups and the reader of the machine where it has one.
// Without a reader of the machine the guard runs in the unsupported mode.
func platform() seams {
	return seams{
		levels:      cgroup.ProcessLevels(),
		host:        hostmem.Default(),
		runtime:     newRuntimeReader(),
		clock:       realClock{},
		freeOS:      debug.FreeOSMemory,
		freeRuntime: newRuntimeReader(),
		jitter:      newJitter(),
	}
}
