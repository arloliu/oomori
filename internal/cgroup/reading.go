package cgroup

import (
	"errors"
	"fmt"
)

// MaxBytes is the largest amount of memory a reading or a bound may be, 2^60 bytes.
// No machine has that much.
// A larger reading is an error, not a value to clamp:
// clamping two large operands to one ceiling would cancel a real difference between them.
const MaxBytes = 1 << 60

// noLimitV1 is the least value of a cgroup v1 limit that means no limit.
// The kernel writes the top of the int64 range rounded down to the page size,
// so the number depends on the page size and the test must not.
const noLimitV1 = 1 << 62

// ErrNoHierarchy is returned for cgroup v1 with memory.use_hierarchy of 0 at a visible level.
// The limit of a level does not apply to the levels below it then, and no arithmetic is defined for that.
var ErrNoHierarchy = errors.New("cgroup v1 with memory.use_hierarchy of 0 is not supported")

// Reading is what one cgroup level reads at one moment.
type Reading struct {
	// Path is the cgroup of the level.
	Path string
	// Limited is false for a level with no limit, and Limit is 0 then.
	Limited bool
	// Limit is the memory limit of the level, in bytes.
	Limit uint64
	// Usage is the memory charged to the level, page cache included, in bytes.
	Usage uint64
	// InactiveFile is the inactive file pages of the level, in bytes.
	InactiveFile uint64
}

// Sub returns a minus b, and 0 when b is the larger: every subtraction of readings clamps at zero.
func Sub(a, b uint64) uint64 {
	if b >= a {
		return 0
	}

	return a - b
}

// CheckBytes returns an error for an amount above MaxBytes.
func CheckBytes(what string, v uint64) error {
	if v > MaxBytes {
		return fmt.Errorf("%s of %d bytes is above 2^60", what, v)
	}

	return nil
}

// limitV1 combines the two limits a cgroup v1 level reports: its own, and the least of the hierarchy down to it.
// Each is tested for "no limit" first, and the level has no limit only when both have none.
func limitV1(own, hierarchical uint64) (limit uint64, limited bool, err error) {
	for _, v := range []uint64{own, hierarchical} {
		if v >= noLimitV1 {
			continue
		}
		if err := CheckBytes("a limit", v); err != nil {
			return 0, false, err
		}
		if !limited || v < limit {
			limit, limited = v, true
		}
	}

	return limit, limited, nil
}

// WorkingSet returns the usage without the inactive file pages.
// The two are not read at the same instant, so the pages can exceed the usage, and the result is 0 then.
func (r Reading) WorkingSet() uint64 {
	return Sub(r.Usage, r.InactiveFile)
}

// Headroom returns the room left under the limit of the level, which is 0 when the working set is at or over it.
//
// Returns:
//   - uint64: the room left, in bytes
//   - bool: false for a level with no limit, which has no such term
func (r Reading) Headroom() (uint64, bool) {
	if !r.Limited {
		return 0, false
	}

	return Sub(r.Limit, r.WorkingSet()), true
}
