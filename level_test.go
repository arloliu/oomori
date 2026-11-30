package oomori

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextLevel(t *testing.T) {
	t.Parallel()
	const low, hyst = 100, 20
	tests := []struct {
		name   string
		prev   Level
		budget int64
		want   Level
	}{
		{"normal stays at the threshold", LevelNormal, 100, LevelNormal},
		{"normal to low under the threshold", LevelNormal, 99, LevelLow},
		{"normal to critical in one sample", LevelNormal, 0, LevelCritical},
		{"normal to critical below 0", LevelNormal, -5, LevelCritical},
		{"low stays inside the hysteresis", LevelLow, 119, LevelLow},
		{"low to normal past the hysteresis", LevelLow, 120, LevelNormal},
		{"low to critical", LevelLow, 0, LevelCritical},
		{"low is not critical above 0", LevelLow, 1, LevelLow},
		{"critical stays inside the hysteresis", LevelCritical, 20, LevelCritical},
		{"critical to low past the hysteresis", LevelCritical, 21, LevelLow},
		{"critical to low under the threshold of normal", LevelCritical, 119, LevelLow},
		{"critical to normal in one sample", LevelCritical, 120, LevelNormal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, nextLevel(tt.prev, tt.budget, low, hyst))
		})
	}
}

func TestNextLevelWithAHysteresisAboveTheThreshold(t *testing.T) {
	t.Parallel()
	const low, hyst = 10, 50
	assert.Equal(t, LevelCritical, nextLevel(LevelCritical, 50, low, hyst), "critical holds above the low threshold")
	assert.Equal(t, LevelLow, nextLevel(LevelCritical, 51, low, hyst))
	assert.Equal(t, LevelNormal, nextLevel(LevelCritical, 60, low, hyst))
	assert.Equal(t, LevelNormal, nextLevel(LevelNormal, 11, low, hyst))
}

func TestNextLevelWithoutALowLevel(t *testing.T) {
	t.Parallel()
	assert.Equal(t, LevelNormal, nextLevel(LevelNormal, 1, 0, 20))
	assert.Equal(t, LevelCritical, nextLevel(LevelCritical, 20, 0, 20))
	assert.Equal(t, LevelNormal, nextLevel(LevelCritical, 21, 0, 20), "low is never entered")
}

func TestLevelFollowsThePublishedBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t)
	assert.Equal(t, LevelNormal, g.Level())
	// The defaults: low under a tenth of the total, and a hysteresis of a fiftieth.
	for _, step := range []struct {
		available uint64
		want      Level
	}{
		{99, LevelLow}, {0, LevelCritical}, {20, LevelCritical}, {21, LevelLow},
		{119, LevelLow}, {120, LevelNormal}, {0, LevelCritical}, {500, LevelNormal},
	} {
		h.setHost(step.available)
		require.NoError(t, g.sample())
		assert.Equal(t, step.want, g.Level(), "at a budget of %d", step.available)
		assert.Equal(t, step.want, g.Stats().Level)
	}
}

func TestLevelThresholdsAreOptionsAndSharesOfTheTotal(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithLowLevel(0.3), WithLevelHysteresis(0.1))
	h.setHost(299)
	require.NoError(t, g.sample())
	assert.Equal(t, LevelLow, g.Level())
	h.setHost(399)
	require.NoError(t, g.sample())
	assert.Equal(t, LevelLow, g.Level())

	// The total doubles between two samples, and the thresholds with it.
	h.reads.set(func(f *fakeReads) { f.total, f.available = 2000, 700 })
	require.NoError(t, g.sample())
	assert.Equal(t, LevelLow, g.Level(), "under 600 and the hysteresis of 200")
	h.setHost(800)
	require.NoError(t, g.sample())
	assert.Equal(t, LevelNormal, g.Level())
}

func TestLevelDoesNotCountWhatIsHeld(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t)
	reserve(t, g, 1000)
	require.NoError(t, g.sample())
	assert.Zero(t, g.Available())
	assert.Equal(t, LevelNormal, g.Level())
}

func TestLevelKeptByAFailedSampleAndByAStaleGuard(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	g := h.guard(t, WithInterval(100*time.Millisecond))
	h.setHost(50)
	require.NoError(t, g.sample())
	require.Equal(t, LevelLow, g.Level())

	h.reads.set(func(f *fakeReads) { f.available, f.hostErr = 0, errors.New("unreadable") })
	require.Error(t, g.sample())
	assert.Equal(t, StateDegraded, g.stateNow())
	assert.Equal(t, LevelLow, g.Level(), "a failed sample is not critical")

	h.clock.advance(2 * time.Second)
	g.watch()
	assert.Equal(t, StateStale, g.stateNow())
	assert.Equal(t, LevelLow, g.Level(), "a stale guard is not critical")

	require.NoError(t, g.Close())
	assert.Equal(t, LevelLow, g.Level())
}

func TestLevelNames(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "normal", LevelNormal.String())
	assert.Equal(t, "low", LevelLow.String())
	assert.Equal(t, "critical", LevelCritical.String())
	assert.Equal(t, "unknown", Level(9).String())
}
