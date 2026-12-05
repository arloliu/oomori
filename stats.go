package oomori

import "time"

// MemoryStats is what a guard reports about itself.
// Its values are read one after another and can be an instant apart.
type MemoryStats struct {
	// State is the state of the guard.
	State State
	// Level is the pressure level of the last published sample.
	Level Level
	// LastSuccess is when the last successful sample began, and zero in the unsupported mode.
	LastSuccess time.Time
	// LastError is why the last sample failed, and nil after a success.
	LastError error
	// Failures is the number of samples in a row that failed.
	Failures int
	// CgroupVisible reports whether the last successful sample saw any cgroup level.
	CgroupVisible bool
	// Cgroups are the readings of the visible cgroup levels that have memory files, the process's own first.
	Cgroups []CgroupStats
	// Tightest is the term with the least headroom: a cgroup level by its path,
	// or TightestHost, TightestBound or TightestGoRuntime.
	Tightest string
	// Total is the most the process can use, in bytes, from the last successful sample.
	Total uint64
	// Budget is the least headroom minus the safety margin, in bytes; it can be negative.
	Budget int64
	// Available is the budget minus what is held, in bytes; it can be negative.
	Available int64
	// Held is the budget minus the available amount, and never below 0.
	Held int64
	// Pending is what was released and not yet given back by a sample.
	Pending int64
	// Rejections is the number of requests rejected with ErrInsufficientMemory,
	// and of calls to Reserve that ended with the context's error after waiting for room.
	Rejections uint64
	// FreeCalls is the number of calls to debug.FreeOSMemory the guard has made,
	// and FreeCallsHelped how many of them lowered what the Go runtime holds by a hundredth of the total.
	FreeCalls       uint64
	FreeCallsHelped uint64
}

// CgroupStats is the reading of one cgroup level.
type CgroupStats struct {
	// Path is the cgroup of the level.
	Path string
	// Limited is false for a level with no limit, and Limit is 0 then.
	Limited bool
	// Limit is the memory limit of the level, in bytes.
	Limit uint64
	// Usage is the memory charged to the level, in bytes.
	Usage uint64
	// WorkingSet is the usage without the inactive file pages, in bytes.
	WorkingSet uint64
}

// String returns the name of the state.
func (s State) String() string {
	switch s {
	case StateHealthy:
		return "healthy"
	case StateDegraded:
		return "degraded"
	case StateStale:
		return "stale"
	case StateClosed:
		return "closed"
	case StateUnsupported:
		return "unsupported"
	default:
		return "unknown"
	}
}

// Stats returns the statistics of the guard, in every state.
func (g *Guard) Stats() MemoryStats {
	g.mu.Lock()
	st := MemoryStats{
		LastSuccess:   g.lastSuccess,
		LastError:     g.lastErr,
		Failures:      g.failures,
		CgroupVisible: g.last.visible,
		Total:         g.last.total,
	}
	last := g.last
	// What the running sample took is still pending until it is published; a sample moves it under mu.
	st.Pending = g.pending.Load() + g.inFlight.Load()
	g.mu.Unlock()

	st.State = State(g.state.Load())
	st.Level = Level(g.level.Load())
	st.Budget = g.budget.Load()
	st.Available = g.available.Load()
	st.Rejections = g.rejections.Load()
	st.FreeCalls, st.FreeCallsHelped = g.freeCalls.Load(), g.freeHelped.Load()
	// Without a host reader nothing was ever sampled, in the unsupported state and after Close alike.
	if g.seams.host == nil {
		return st
	}
	st.Held = max(st.Budget-st.Available, 0)
	st.Tightest = last.tightest()
	for _, lv := range last.terms.levels {
		st.Cgroups = append(st.Cgroups, CgroupStats{
			Path: lv.Path, Limited: lv.Limited, Limit: lv.Limit, Usage: lv.Usage, WorkingSet: lv.WorkingSet(),
		})
	}

	return st
}
