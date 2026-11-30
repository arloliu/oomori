package oomori

// The pressure levels of a guard.
const (
	// LevelNormal means the budget of the last published sample is at or above the low threshold.
	LevelNormal Level = iota
	// LevelLow means that budget is under the low threshold: memory is running short.
	LevelLow
	// LevelCritical means that budget is used up: it is at or under 0.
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

// Level returns the pressure level, by one atomic load.
func (g *guard) Level() Level {
	return Level(g.level.Load())
}

// setLevel stores the level the sample s gives.
// The caller holds mu.
func (g *guard) setLevel(s sampled) {
	// Each threshold is a share of a total of at most 2^60.
	low := int64(margin(s.total, g.cfg.lowParts))   //nolint:gosec // at most 2^60
	hyst := int64(margin(s.total, g.cfg.hystParts)) //nolint:gosec // at most 2^60
	if g.cfg.lowMultiple > 0 {
		// The larger a process, the sooner its level is low: own usage above lowMultiple times the budget.
		low = int64(float64(s.own) / g.cfg.lowMultiple)
	}
	g.level.Store(int32(nextLevel(Level(g.level.Load()), s.budget, low, hyst)))
}
