package oomori

import (
	"errors"
	"os"

	"github.com/arloliu/oomori/internal/cgroup"
	"github.com/arloliu/oomori/internal/hostmem"
)

// terms are the readings one answer is computed from.
// They hold no platform detail, so every platform with a host reader uses the same formulas.
type terms struct {
	// levels are the readings of the visible cgroup levels that gave one, the lowest first.
	levels []cgroup.Reading
	// hostTotal is the memory of the machine, in bytes.
	hostTotal uint64
	// hostAvailable is the memory available on the machine, in bytes, and never more than hostTotal.
	hostAvailable uint64
	// bound is the upper bound the caller supplied, in bytes, and 0 when there is none.
	bound uint64
}

// TotalMemory returns the most memory the process can use, in bytes.
//
// It is the least of the memory of the machine, the limit of every cgroup level the process can see,
// on cgroup v1 and v2, and the upper bound in the environment variable OOMORI_MEMORY_LIMIT when that is set.
// With no cgroup, with no limit, or with a limit above the memory of the machine, it is the memory of the machine.
//
// It reads files on every call and is not meant for a hot path.
// A limit on a cgroup level the process cannot see is not in the result.
// Its signature is that of a limit provider of automemlimit.
//
// On Windows and macOS there is no cgroup: it is the least of the memory of the machine and that bound,
// and a limit on the process, such as a job object or a container, is not read.
// On Windows the read of the machine has never been run.
// On any other platform it returns errors.ErrUnsupported and reads nothing.
//
// Returns:
//   - uint64: the total, in bytes
//   - error: a file that cannot be read or understood, a cgroup that cannot be resolved,
//     cgroup v1 with memory.use_hierarchy of 0, a value of OOMORI_MEMORY_LIMIT that is not a size from 1 to 2^60 bytes,
//     or errors.ErrUnsupported on a platform without a reader
func TotalMemory() (uint64, error) {
	t, err := platformTerms(os.Getenv(envLimit))
	if err != nil {
		return 0, err
	}

	return t.total(), nil
}

// AvailableMemory returns how much memory is left to the process now, in bytes.
//
// It is the least room over the machine, every cgroup level the process can see
// and the upper bound in OOMORI_MEMORY_LIMIT when that is set.
// Page cache that can be dropped does not count as used.
// It is 0, and not an error, when a level is at or over its limit.
// It subtracts no safety margin and does not look at the Go runtime.
//
// It reads files on every call and is not meant for a hot path.
// The usage of a cgroup level the process cannot see is not in the result, so the number can be optimistic.
//
// On Windows and macOS there is no cgroup, and against the bound the used memory of the whole machine counts as the process's.
// On any other platform it returns errors.ErrUnsupported and reads nothing.
//
// Returns:
//   - uint64: the available amount, in bytes, never more than TotalMemory returns from the same readings
//   - error: the errors of TotalMemory
func AvailableMemory() (uint64, error) {
	t, err := platformTerms(os.Getenv(envLimit))
	if err != nil {
		return 0, err
	}

	return t.rawAvailable(), nil
}

// platformTerms takes one set of readings of the running process.
// A platform without a reader of the machine is not supported, whatever the bound says.
func platformTerms(limit string) (terms, error) {
	host := hostmem.Default()
	if host == nil {
		return terms{}, errors.ErrUnsupported
	}

	return readTerms(cgroup.ReadProcess, host, limit)
}

// readTerms takes one set of readings: the bound, the levels of the cgroup, and the machine.
// The bound is validated before anything is read, so a bad value is an error on every host.
// On a platform without cgroups levels returns nothing.
func readTerms(levels func() ([]cgroup.Reading, error), host hostmem.Reader, limit string) (terms, error) {
	var t terms
	var err error
	if t.bound, err = envBound(limit); err != nil {
		return terms{}, err
	}
	if t.levels, err = levels(); err != nil {
		return terms{}, err
	}
	if t.hostTotal, t.hostAvailable, err = host(); err != nil {
		return terms{}, err
	}

	return t, nil
}

// total returns the most the process can use:
// the least of the memory of the machine, the limit of every limited level and the bound.
func (t terms) total() uint64 {
	total := t.hostTotal
	for _, lv := range t.levels {
		if lv.Limited {
			total = min(total, lv.Limit)
		}
	}
	if t.bound != 0 {
		total = min(total, t.bound)
	}

	return total
}

// rawAvailable returns how much is left now:
// the least room over every limited level, the machine and the bound.
// The level with the least room decides, which need not be the one with the lowest limit.
func (t terms) rawAvailable() uint64 {
	available := t.hostAvailable
	for _, lv := range t.levels {
		if room, limited := lv.Headroom(); limited {
			available = min(available, room)
		}
	}
	if t.bound != 0 {
		available = min(available, cgroup.Sub(t.bound, t.ownWorkingSet()))
	}

	return available
}

// ownWorkingSet returns the usage the bound is compared with:
// the working set of the lowest level that gave a reading,
// and the used memory of the whole machine when no level gave one.
func (t terms) ownWorkingSet() uint64 {
	if len(t.levels) > 0 {
		return t.levels[0].WorkingSet()
	}

	return cgroup.Sub(t.hostTotal, t.hostAvailable)
}
