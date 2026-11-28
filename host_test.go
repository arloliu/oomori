package oomori

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The layout of MEMORYSTATUSEX as Microsoft documents it: DWORD dwLength, DWORD dwMemoryLoad,
// then seven DWORDLONG fields from ullTotalPhys to ullAvailExtendedVirtual, 64 bytes on 32-bit and 64-bit Windows.
func TestMemoryStatusExLayout(t *testing.T) {
	t.Parallel()
	var s memoryStatusEx

	assert.Equal(t, uintptr(64), unsafe.Sizeof(s))
	assert.Equal(t, uint32(64), newMemoryStatusEx().length)
	assert.Equal(t, uintptr(8), unsafe.Offsetof(s.totalPhys))
	assert.Equal(t, uintptr(16), unsafe.Offsetof(s.availPhys))
	assert.Equal(t, uintptr(56), unsafe.Offsetof(s.availExtendedVirtual))
}

// The fixture is written from the documented layout, not captured from a machine: Windows has never run these tests.
// A machine with 16 GiB, 6 GiB of it available, and page file and virtual amounts that must not be taken instead.
func TestHostFromMemoryStatusFixture(t *testing.T) {
	t.Parallel()
	var raw bytes.Buffer
	for _, v := range []any{
		uint32(64), uint32(62),
		uint64(16 << 30), uint64(6 << 30),
		uint64(24 << 30), uint64(9 << 30),
		uint64(128 << 40), uint64(127 << 40), uint64(0),
	} {
		require.NoError(t, binary.Write(&raw, binary.LittleEndian, v))
	}
	require.Equal(t, 64, raw.Len())

	// Windows fills the struct's memory, as this copy does; both are little-endian.
	var s memoryStatusEx
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&s)), unsafe.Sizeof(s)), raw.Bytes())
	total, available, err := hostFromMemoryStatus(s)
	require.NoError(t, err)
	assert.Equal(t, uint64(16<<30), total)
	assert.Equal(t, uint64(6<<30), available)
}

func TestHostAmounts(t *testing.T) {
	t.Parallel()

	total, available, err := hostAmounts(8<<30, 9<<30)
	require.NoError(t, err)
	assert.Equal(t, uint64(8<<30), total)
	assert.Equal(t, total, available, "the available amount is never more than the total")

	for _, tt := range [][2]uint64{{1<<60 + 1, 0}, {8 << 30, 1<<60 + 1}, {math.MaxUint64, math.MaxUint64}} {
		_, _, err := hostAmounts(tt[0], tt[1])
		require.Error(t, err, "%d %d", tt[0], tt[1])
	}
	_, _, err = hostAmounts(1<<60, 1<<60)
	require.NoError(t, err, "2^60 is the largest amount")
}

// A platform without cgroups: the machine and the bound, with the machine's used memory against the bound.
func TestHostTerms(t *testing.T) {
	t.Parallel()
	host := func() (uint64, uint64, error) { return 16 * gib, 10 * gib, nil }

	tm, err := hostTerms(host, "")
	require.NoError(t, err)
	assert.Equal(t, uint64(16*gib), tm.total())
	assert.Equal(t, uint64(10*gib), tm.rawAvailable())

	tm, err = hostTerms(host, "8Gi")
	require.NoError(t, err)
	assert.Equal(t, uint64(8*gib), tm.total())
	assert.Equal(t, uint64(2*gib), tm.rawAvailable(), "the bound less the 6 GiB the machine uses")

	_, err = hostTerms(func() (uint64, uint64, error) { panic("read before the bound was checked") }, "0")
	require.Error(t, err)

	errHost := errors.New("no reading")
	_, err = hostTerms(func() (uint64, uint64, error) { return 0, 0, errHost }, "")
	require.ErrorIs(t, err, errHost)
}

// A guard with a host reader and no cgroup levels, as on Windows and macOS.
func TestGuardWithoutCgroups(t *testing.T) {
	t.Parallel()
	reads := &fakeReads{total: 16 * gib, available: 10 * gib, rt: goRuntime{limit: math.MaxInt64}}
	g, err := newGuard(seams{host: reads.host, runtime: reads.runtime, clock: &fakeClock{}}, "8Gi",
		[]Option{WithSafetyMargin(0.125)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })

	st := g.Stats()
	assert.Equal(t, StateHealthy, st.State)
	assert.False(t, st.CgroupVisible)
	assert.Equal(t, uint64(8*gib), st.Total)
	assert.Equal(t, "bound", st.Tightest)
	assert.Equal(t, int64(gib), g.Available(), "the 2 GiB left under the bound, less an eighth of 8 GiB")
}
