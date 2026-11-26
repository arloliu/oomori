package oomori

import "github.com/arloliu/oomori/internal/cgroup"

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

// hostReader returns the memory of the machine and how much of it is available, in bytes.
// The available amount it returns is never more than the total.
type hostReader func() (total, available uint64, err error)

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
