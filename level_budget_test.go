package oomori

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// levelBudgetAt samples with the kernel leaving room and returns the budget and the budget the level is read from.
func levelBudgetAt(t *testing.T, h *harness, g *guard, room uint64) (int64, int64) {
	t.Helper()
	h.setHost(room)
	require.NoError(t, g.sample())
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.last.budget, g.last.levelBudget
}

func TestLevelBudgetFallsWithTheKernelsRoomAndNotByTheFreeHeap(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	// The Go runtime has 700 of room with its free heap of 300, and 400 without: the budget drops the free heap under 400.
	h.reads.rt = goRuntime{limit: 800, total: 400, heapFree: 300}
	g := h.guard(t)

	budget, level := levelBudgetAt(t, h, g, 600)
	for room := uint64(590); room >= 300; room -= 10 {
		b, l := levelBudgetAt(t, h, g, room)
		assert.LessOrEqual(t, level-l, int64(10), "the level's budget falls by no more than the room did, at %d", room)
		if room == 390 {
			assert.Equal(t, int64(310), budget-b, "the budget falls by the free heap in one sample")
		}
		budget, level = b, l
	}
}

func TestLevelBudgetIsTheBudgetOfAProcessWithNoFreeHeap(t *testing.T) {
	t.Parallel()
	for _, room := range []uint64{900, 500, 400, 390, 100, 0} {
		h := newHarness(1000)
		h.reads.rt = goRuntime{limit: 800, total: 400, heapFree: 300}
		_, level := levelBudgetAt(t, h, h.guard(t), room)

		// The same runtime with the free heap returned: the kernel's room is given, so it stays.
		none := newHarness(1000)
		none.reads.rt = goRuntime{limit: 800, total: 100}
		budget, same := levelBudgetAt(t, none, none.guard(t), room)
		assert.Equal(t, budget, level, "at %d", room)
		assert.Equal(t, budget, same, "with no free heap the two are one, at %d", room)
	}
}

func TestLevelPassesLowBesideAFreeHeapLargerThanTheBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(1000)
	// A free heap of 700 beside a budget of 650: the budget is under 0 as soon as the kernel leaves less than 50.
	h.reads.rt = goRuntime{limit: 800, total: 750, heapFree: 700}
	g := h.guard(t, WithSafetyMargin(0.1))

	var seen []Level
	for room := uint64(300); room >= 30; room -= 30 {
		budget, _ := levelBudgetAt(t, h, g, room)
		if room >= 50 {
			assert.Equal(t, int64(650), budget, "the budget and what is admitted stay as they are, at %d", room)
			assert.Equal(t, int64(650), g.Available())
		}
		if l := g.Level(); len(seen) == 0 || seen[len(seen)-1] != l {
			seen = append(seen, l)
		}
	}
	assert.Equal(t, []Level{LevelNormal, LevelLow, LevelCritical}, seen)
}
