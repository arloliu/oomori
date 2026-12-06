package oomori

// The pressure levels of a guard.
// A level is entered at its threshold and left only once the budget has risen past it by the hysteresis,
// which WithLevelHysteresis sets: between the two the level is the one that was entered.
const (
	// LevelNormal means the budget of the last published sample is at or above the low threshold,
	// and has reached that threshold plus the hysteresis since the level was last low or critical.
	LevelNormal Level = iota
	// LevelLow means memory is running short: that budget fell under the low threshold,
	// and has not reached the threshold plus the hysteresis since.
	LevelLow
	// LevelCritical means that budget was used up, at or under 0, and has not risen above the hysteresis since.
	LevelCritical
)

// Level is the pressure level of a guard; see the Level constants.
type Level int32

// String returns the name of the level.
func (l Level) String() string {
	switch l {
	case LevelNormal:
		return "normal"
	case LevelLow:
		return "low"
	case LevelCritical:
		return "critical"
	default:
		return "unknown"
	}
}

// nextLevel returns the level a published sample gives, from the level before it.
// A level is entered at its threshold and left only past the hysteresis:
// critical at a budget of 0 or less, and left above hyst;
// low under the threshold low, and left at low plus hyst.
// One sample can take the level from normal to critical and back.
func nextLevel(prev Level, budget, low, hyst int64) Level {
	if budget <= 0 || prev == LevelCritical && budget <= hyst {
		return LevelCritical
	}
	if budget < low || prev != LevelNormal && budget < low+hyst {
		return LevelLow
	}

	return LevelNormal
}

// Level returns the pressure level of the last published sample, by one atomic load.
// It is computed from the budget, so what is held in reservations does not move it.
// A sample that fails keeps the level, and so does a stale guard: Stats tells that the guard cannot sample.
func (g *Guard) Level() Level {
	return Level(g.level.Load())
}

// setLevel stores the level the sample s gives.
// The caller holds mu.
func (g *Guard) setLevel(s sampled) {
	// Each threshold is a share of a total of at most 2^60.
	low := int64(margin(s.total, g.cfg.lowParts))   //nolint:gosec // at most 2^60
	hyst := int64(margin(s.total, g.cfg.hystParts)) //nolint:gosec // at most 2^60
	g.level.Store(int32(nextLevel(Level(g.level.Load()), s.budget, low, hyst)))
}
