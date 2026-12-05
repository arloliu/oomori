package oomori

import (
	"math"

	"github.com/arloliu/oomori/internal/cgroup"
)

// The terms a sample's tightest term can be.
const (
	termHost    = "host"
	termBound   = "bound"
	termRuntime = "go runtime"
)

// goRuntime is what one sample reads of the Go runtime, in bytes.
type goRuntime struct {
	// limit is GOMEMLIMIT, which reads math.MaxInt64 when it is unset.
	limit uint64
	// total is all the memory the runtime has mapped.
	total uint64
	// released is the heap memory the runtime has given back to the system.
	released uint64
	// objects is the heap memory held by objects, live or not yet collected.
	objects uint64
	// heapFree is heap memory the runtime holds free and has not given back to the system.
	heapFree uint64
	// live is the heap the last collection marked live, and cycles counts the collections completed.
	// Neither enters the budget: the guard reads them only to choose when to return memory.
	live   uint64
	cycles uint64
}

// spare is the memory of the process that the runtime reuses before it asks the system for more:
// the free heap it holds.
// Objects made since the last collection are not spare, even under GOMEMLIMIT:
// the live heap of the last collection does not count what was made and kept since,
// so the difference can be memory that is still reachable.
func (r goRuntime) spare() uint64 {
	return r.heapFree
}

// used is what the runtime holds from the system: everything it mapped, less what it released.
func (r goRuntime) used() uint64 {
	return cgroup.Sub(r.total, r.released)
}

// reclaimable is the most a collection and a return of free memory could give back to the system:
// every heap object and the free heap the runtime still holds.
// Which objects are garbage is known only after a collection;
// one live at the last collection and dropped since reads as live until the next,
// so the live heap of the last collection cannot be subtracted.
func (r goRuntime) reclaimable() uint64 {
	return r.objects + r.heapFree
}

// garbage estimates what a collection and a return of free memory would give back:
// the objects beyond the heap the last collection marked live, and the free heap.
// It can be too low: an object live at the last collection and dropped since is not in it.
// It can be too high: an object made since the last collection and still reachable is in it.
func (r goRuntime) garbage() uint64 {
	return cgroup.Sub(r.objects, r.live) + r.heapFree
}

// sampled is everything one sample computed, kept for the statistics.
type sampled struct {
	terms   terms
	visible bool
	total   uint64
	raw     uint64
	// goRoom is the headroom of the Go runtime layer, and goLimited is false when it has no term.
	goRoom    uint64
	goLimited bool
	budget    int64
	// levelBudget is the budget with no free heap added to the room the kernel reports: the level is read from it.
	levelBudget int64
	// reclaimable is what the Go runtime could give back, as goRuntime.reclaimable says,
	// and garbage what it likely gives back, as goRuntime.garbage says.
	reclaimable uint64
	garbage     uint64
	// cycles counts the collections the Go runtime completed.
	cycles uint64
}

// margin returns total × parts / 1000000, rounded down, without an intermediate value that could overflow.
func margin(total, parts uint64) uint64 {
	return total/partsPerUnit*parts + total%partsPerUnit*parts/partsPerUnit
}

// headroom returns the room the Go runtime has left under GOMEMLIMIT.
// The memory counted against the limit is the total minus what was released,
// and the guard counts that minus the spare memory, which the runtime reuses before it maps more.
//
// Returns:
//   - uint64: the room left, in bytes, and 0 when the runtime is at or over its limit
//   - bool: false when GOMEMLIMIT is unset, and the layer has no term
func (r goRuntime) headroom() (uint64, bool) {
	if r.limit == math.MaxInt64 {
		return 0, false
	}

	return cgroup.Sub(r.limit, cgroup.Sub(r.used(), r.spare())), true
}

// compute returns what a sample yields from its readings and the margin in parts per million.
func compute(t terms, visible bool, rt goRuntime, parts uint64) sampled {
	s := sampled{terms: t, visible: visible, total: t.total(), raw: t.rawAvailable(),
		reclaimable: rt.reclaimable(), garbage: rt.garbage(), cycles: rt.cycles}
	s.goRoom, s.goLimited = rt.headroom()
	// What the runtime holds spare counts as used in every term the kernel reports.
	// It is room for the process only where the runtime, without it, leaves less room than the kernel:
	// then the runtime returns the free heap before it grows past GOMEMLIMIT, though the heap be in pieces too small to reuse.
	// Elsewhere a large allocation the pieces cannot hold makes the runtime map more than the kernel's room.
	levelRoom := s.raw
	if spare := rt.spare(); spare > 0 && s.goLimited && cgroup.Sub(s.goRoom, spare) <= s.raw {
		s.raw = min(s.raw+spare, s.total)
	}
	room := s.raw
	if s.goLimited {
		room = min(room, s.goRoom)
		levelRoom = min(levelRoom, s.goRoom)
	}
	// Each operand is at most 2^60, so neither the conversions nor the difference leave the int64 range.
	s.budget = int64(room) - int64(margin(s.total, parts)) //nolint:gosec // both are at most 2^60
	// The budget drops the free heap in one sample, when the kernel's room falls under the runtime's less the free heap.
	// The level never adds it, so it falls with the kernel's room.
	s.levelBudget = int64(levelRoom) - int64(margin(s.total, parts)) //nolint:gosec // both are at most 2^60

	return s
}

// tightest returns the term with the least headroom: a cgroup level by its path, the host, the bound or the Go runtime.
func (s sampled) tightest() string {
	name, least := termHost, s.terms.hostAvailable
	for _, lv := range s.terms.levels {
		if room, limited := lv.Headroom(); limited && room < least {
			name, least = lv.Path, room
		}
	}
	if s.terms.bound != 0 {
		if room := cgroup.Sub(s.terms.bound, s.terms.ownWorkingSet()); room < least {
			name = termBound
		}
	}
	// Every kernel term gains the spare memory alike, when it gains it, so the Go runtime is weighed against the raw amount.
	if s.goLimited && s.goRoom < s.raw {
		name = termRuntime
	}

	return name
}
