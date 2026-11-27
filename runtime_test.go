package oomori

import (
	"math"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not parallel: the memory limit of the Go runtime is global to the process.
func TestRuntimeReaderFollowsSetMemoryLimit(t *testing.T) {
	old := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(old) })
	read := newRuntimeReader()

	debug.SetMemoryLimit(math.MaxInt64)
	rt, err := read()
	require.NoError(t, err)
	_, limited := rt.headroom()
	assert.False(t, limited, "GOMEMLIMIT unset: the layer has no term")
	assert.NotZero(t, rt.total)

	for _, limit := range []int64{1 << 40, 1 << 34, 1 << 42} {
		debug.SetMemoryLimit(limit)
		rt, err := read()
		require.NoError(t, err)
		assert.Equal(t, uint64(limit), rt.limit) //nolint:gosec // positive test values
	}

	debug.SetMemoryLimit(1) // below what the runtime already uses
	rt, err = read()
	require.NoError(t, err)
	room, limited := rt.headroom()
	assert.True(t, limited)
	assert.Zero(t, room, "usage above the limit: the headroom is 0")
}

func TestRuntimeReaderAllocatesNothing(t *testing.T) {
	read := newRuntimeReader()
	assert.Zero(t, testing.AllocsPerRun(100, func() { _, _ = read() }))
}

func BenchmarkRuntimeRead(b *testing.B) {
	read := newRuntimeReader()
	b.ReportAllocs()
	for b.Loop() {
		_, _ = read()
	}
}
