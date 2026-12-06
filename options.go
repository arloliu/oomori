package oomori

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/arloliu/oomori/internal/bytesize"
	"github.com/arloliu/oomori/internal/cgroup"
)

// The defaults of a guard created without options, as the owner chose them after the out-of-memory experiments.
const (
	defaultInterval       = 100 * time.Millisecond
	defaultMargin         = 0.2
	defaultLowLevel       = 0.1
	defaultHysteresis     = 0.02
	defaultStaleIntervals = 10

	// partsPerUnit is the resolution of the safety margin: parts per million.
	partsPerUnit = 1000000

	// envLimit names the environment variable that holds an upper bound supplied by the caller.
	envLimit = "OOMORI_MEMORY_LIMIT"
)

// StalePolicy says what a guard does with a request while it is stale.
type StalePolicy int

const (
	// StaleReject rejects every request with ErrStale while the guard is stale.
	// It is the default.
	StaleReject StalePolicy = iota
	// StaleAdmit admits every request without accounting while the guard is stale,
	// and returns a zero Reservation for it.
	StaleAdmit
)

// Option configures a guard created by New.
type Option func(*config) error

// config is what New was given, validated.
type config struct {
	interval time.Duration
	// parts is the safety margin in parts per million of the total.
	parts uint64
	// lowParts is the threshold of the level low, and hystParts the hysteresis of the levels,
	// each in parts per million of the total.
	lowParts, hystParts uint64
	// staleAge is 0 until it is set or defaulted.
	staleAge  time.Duration
	policy    StalePolicy
	threshold int64
	// bound is the least bound of the options and the environment, and 0 when there is none.
	bound uint64
	// maxGap is the most the gap between two calls to return memory grows to.
	maxGap time.Duration
	// freeOS is true, unless WithoutFreeOSMemory turned it off,
	// when the guard returns free memory to the system for a Reserve that waits or when the room runs short.
	// Reclaim does not look at it.
	freeOS bool
}

// WithInterval sets the sampling interval, which must be above 0.
// The default is 100 ms.
func WithInterval(d time.Duration) Option {
	return func(c *config) error {
		if d <= 0 {
			return fmt.Errorf("interval %v is not above 0", d)
		}
		c.interval = d

		return nil
	}
}

// WithSafetyMargin sets the safety margin as a fraction of the total, at least 0 and below 1.
// It is rounded to the nearest part per million.
// The default is 0.2.
func WithSafetyMargin(fraction float64) Option {
	return func(c *config) error {
		parts, err := fractionParts("safety margin", fraction)
		c.parts = parts

		return err
	}
}

// WithLowLevel sets the budget under which the level is low, as a fraction of the total, at least 0 and below 1.
// 0 leaves two levels, normal and critical.
// Measured without a free heap, a level read low before critical
// where the band was at least twice what the usage grew by between two samples.
// Under a narrower band, or beside a free heap nearly as large as the budget,
// it can go from normal to critical with no low between.
// It is rounded to the nearest part per million.
// The default is 0.1.
func WithLowLevel(fraction float64) Option {
	return func(c *config) error {
		parts, err := fractionParts("low level", fraction)
		c.lowParts = parts

		return err
	}
}

// WithLevelHysteresis sets how far past its threshold the budget must rise before a level is left,
// as a fraction of the total, at least 0 and below 1.
// The level leaves critical once the budget is above it, and low once the budget reaches the low threshold plus it.
// It is rounded to the nearest part per million.
// The default is 0.02.
func WithLevelHysteresis(fraction float64) Option {
	return func(c *config) error {
		parts, err := fractionParts("level hysteresis", fraction)
		c.hystParts = parts

		return err
	}
}

// WithStaleAge sets how long after the start of the last successful sample the guard becomes stale.
// It must be at least one interval.
// The default is 10 intervals.
func WithStaleAge(d time.Duration) Option {
	return func(c *config) error {
		if d <= 0 {
			return fmt.Errorf("stale age %v is not above 0", d)
		}
		c.staleAge = d

		return nil
	}
}

// WithStalePolicy sets what the guard does with a request while it is stale.
// The default is StaleReject.
func WithStalePolicy(p StalePolicy) Option {
	return func(c *config) error {
		if p != StaleReject && p != StaleAdmit {
			return fmt.Errorf("stale policy %d is not known", p)
		}
		c.policy = p

		return nil
	}
}

// WithLargeThreshold sets the size from which Reserve first waits for a fresh sample; TryReserve never waits.
// 0 turns the wait off, and is the default.
func WithLargeThreshold(bytes int64) Option {
	return func(c *config) error {
		if bytes < 0 {
			return fmt.Errorf("large threshold %d is negative", bytes)
		}
		c.threshold = bytes

		return nil
	}
}

// WithoutFreeOSMemory stops the guard from calling debug.FreeOSMemory on its own; Reclaim still calls it.
//
// By default the guard calls it in three cases, on a goroutine of its own, never the sampler's:
// when the room left is less than the garbage the Go runtime likely holds,
// that is the heap objects beyond what the last collection marked live, and the free heap;
// when no collection has completed for 30 seconds and the room left is less than every heap object and the free heap,
// a wait that doubles after each such call, up to two minutes, for as long as the room stays short;
// and when the first Reserve in line has waited through two published samples.
// Memory a program dropped but the runtime has not collected counts as used,
// and the guard stops admitting before the heap grows enough for the runtime to collect it,
// so without the calls the room stays used until the runtime's next collection,
// which under GOGC=off and no GOMEMLIMIT never comes.
// A call starts no sooner than one interval after the last one ended, nor than 20 times the last call's own duration.
// That gap doubles after each call the guard makes on its own, whether or not it returned memory,
// and each time a call lowered what the runtime holds by less than a hundredth of the total,
// up to 30 seconds or what WithMaxFreeGap sets;
// it returns to one interval once the room has not been short, and no call was made, for as long as the gap is.
// The call is a full collection that returns every free page;
// over a large live heap rich in pointers it keeps the processors busy for a second or more.
func WithoutFreeOSMemory() Option {
	return func(c *config) error {
		c.freeOS = false

		return nil
	}
}

// WithMaxFreeGap sets the most the gap between two calls to return memory grows to, above 0 and at most 30 seconds.
// It bounds the growth and not the gap: a gap is never under 20 times as long as the last call took,
// so after a collection of 2 seconds the next is 40 seconds away, whatever the ceiling.
// The gap doubles after each call the guard makes on its own while memory stays short, and after any call that did not help,
// so a process held at the margin of its memory is admitted about what one call in that time returns,
// and a Reserve that waits there, or memory dropped with no call to Reclaim, may wait that long.
// A lower ceiling admits more there for more processor time: every call is a full collection.
// It also stops the growth sooner where the calls cannot help, over a heap that is all live.
// The default is 30 seconds.
func WithMaxFreeGap(d time.Duration) Option {
	return func(c *config) error {
		if d <= 0 || d > maxFreeGap {
			return fmt.Errorf("max free gap %v is not above 0 and at most %v", d, maxFreeGap)
		}
		c.maxGap = d

		return nil
	}
}

// WithMemoryLimit sets an upper bound on the memory the process may use, from 1 to 2^60 bytes.
// The least of every bound given, by an option or by OOMORI_MEMORY_LIMIT, applies.
func WithMemoryLimit(bytes uint64) Option {
	return func(c *config) error {
		if bytes == 0 || bytes > cgroup.MaxBytes {
			return fmt.Errorf("memory limit %d is not from 1 to 2^60 bytes", bytes)
		}
		c.addBound(bytes)

		return nil
	}
}

// WithMemoryLimitString sets an upper bound as a size in the form OOMORI_MEMORY_LIMIT takes, such as 512Mi.
// An empty string is an error: an option that was passed never means no bound.
func WithMemoryLimitString(size string) Option {
	return func(c *config) error {
		bound, err := bytesize.Parse(size)
		if err != nil {
			return fmt.Errorf("memory limit: %w", err)
		}
		c.addBound(bound)

		return nil
	}
}

// configure applies the options over the defaults and the bound in the environment variable.
func configure(env string, opts []Option) (config, error) {
	c := config{
		interval: defaultInterval, parts: uint64(defaultMargin * partsPerUnit),
		lowParts: uint64(defaultLowLevel * partsPerUnit), hystParts: uint64(defaultHysteresis * partsPerUnit),
		freeOS: true,
		maxGap: maxFreeGap,
	}
	var err error
	if c.bound, err = envBound(env); err != nil {
		return config{}, err
	}
	for _, opt := range opts {
		if opt == nil {
			return config{}, invalid(errors.New("a nil option"))
		}
		if err := opt(&c); err != nil {
			return config{}, invalid(err)
		}
	}
	if c.staleAge == 0 {
		// An interval so long that ten of them do not fit a Duration gets the longest stale age there is.
		c.staleAge = math.MaxInt64
		if c.interval <= math.MaxInt64/defaultStaleIntervals {
			c.staleAge = defaultStaleIntervals * c.interval
		}
	}
	if c.staleAge < c.interval {
		return config{}, invalid(fmt.Errorf("stale age %v is below one interval of %v", c.staleAge, c.interval))
	}

	return c, nil
}

// invalid marks err as a setting that is not valid, so that errors.Is finds ErrInvalidConfig in it.
func invalid(err error) error {
	return fmt.Errorf("%w: %w", ErrInvalidConfig, err)
}

// envBound returns the bound that the value of the environment variable gives.
// Unset and empty mean no bound, which is 0; anything else has to be a size.
func envBound(value string) (uint64, error) {
	if value == "" {
		return 0, nil
	}
	bound, err := bytesize.Parse(value)
	if err != nil {
		return 0, invalid(fmt.Errorf("%s is not a size: %w", envLimit, err))
	}

	return bound, nil
}

// fractionParts returns a fraction of the total in parts per million, for the option named name.
func fractionParts(name string, fraction float64) (uint64, error) {
	// A NaN fails this test.
	if !(fraction >= 0 && fraction < 1) {
		return 0, fmt.Errorf("%s %v is not at least 0 and below 1", name, fraction)
	}
	parts := uint64(math.Round(fraction * partsPerUnit))
	if parts >= partsPerUnit {
		return 0, fmt.Errorf("%s %v rounds to 100%%", name, fraction)
	}

	return parts, nil
}

// addBound lowers the bound to b, or sets it when there is none.
func (c *config) addBound(b uint64) {
	if c.bound == 0 || b < c.bound {
		c.bound = b
	}
}
