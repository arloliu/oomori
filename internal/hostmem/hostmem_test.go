package hostmem

import (
	"bytes"
	"encoding/binary"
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

// The fixture is written from the documented layout, not captured from a machine;
// on Windows, TestHostMemoryOnThisMachine checks the reader against the machine.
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
		require.NoError(t, binary.Write(&raw, binary.NativeEndian, v))
	}
	require.Equal(t, 64, raw.Len())

	// Windows fills the struct's memory in the byte order of its machine, as this copy does on the machine of the test.
	var s memoryStatusEx
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&s)), unsafe.Sizeof(s)), raw.Bytes())
	total, available, err := fromMemoryStatus(s)
	require.NoError(t, err)
	assert.Equal(t, uint64(16<<30), total)
	assert.Equal(t, uint64(6<<30), available)
}

// sysctlRaw is a number as syscall.Sysctl returns it: width bytes, less a last one that is 0.
func sysctlRaw(v uint64, width int) string {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	raw := b[:width]
	if raw[width-1] == 0 {
		raw = raw[:width-1]
	}

	return string(raw)
}

func TestSysctlNumber(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		raw  string
		want uint64
	}{
		{"", 0},
		{"\x00\x00\x00", 0},
		{"\x00\x40\x00", 16384},
		{"\x3a\x42\x00\x00\x00\x00\x00", 16954},
		{"\x00\x00\x00\x80\x03\x00\x00", 15032385536},
		{"\xff\xff\xff\xff\xff\xff\xff\xff", math.MaxUint64},
	} {
		got, err := sysctlNumber(tt.raw)
		require.NoError(t, err, "%q", tt.raw)
		assert.Equal(t, tt.want, got, "%q", tt.raw)
	}
	_, err := sysctlNumber("123456789")
	require.Error(t, err, "nine bytes are not an integer of 64 bits")

	assert.Len(t, sysctlRaw(15032385536, 8), 7, "what the runner returned for hw.memsize")
	assert.Len(t, sysctlRaw(math.MaxUint32, 4), 4)
}

// The values are those of one read on macOS 26.7.2, kernel xnu-12377 on arm64, a runner with 14 GiB:
// the sizes and the counts of pages as sysctl returned them, and the purgeable pages as vm_stat printed them.
// The size is 64 bits wide there and the other counts 32; the purgeable count is wider than 32 bits,
// and is given 64 here, which was not read.
func TestHostFromDarwinFixture(t *testing.T) {
	t.Parallel()
	m := darwinMemory{
		memsize:   sysctlRaw(15032385536, 8),
		pageSize:  sysctlRaw(16384, 4),
		free:      sysctlRaw(16954, 4),
		external:  sysctlRaw(524368, 4),
		purgeable: sysctlRaw(4710, 8),
	}
	total, available, err := fromDarwin(m)
	require.NoError(t, err)
	assert.Equal(t, uint64(14<<30), total)
	assert.Equal(t, uint64(16954+524368+4710)*16384, available)

	// More pages than the machine has: the available amount is never more than the total.
	m.external = sysctlRaw(1<<30, 4)
	_, available, err = fromDarwin(m)
	require.NoError(t, err)
	assert.Equal(t, total, available)

	for name, bad := range map[string]darwinMemory{
		"a size of nine bytes":  {memsize: "123456789", pageSize: m.pageSize},
		"no page size":          {memsize: m.memsize},
		"a count above 2^60":    {memsize: m.memsize, pageSize: m.pageSize, free: sysctlRaw(1<<61, 8)},
		"pages times page size": {memsize: m.memsize, pageSize: sysctlRaw(1<<40, 8), free: sysctlRaw(1<<30, 4)},
		"a size above 2^60":     {memsize: sysctlRaw(1<<61, 8), pageSize: m.pageSize},
	} {
		_, _, err := fromDarwin(bad)
		require.Error(t, err, name)
	}
}

func TestHostAmounts(t *testing.T) {
	t.Parallel()

	total, available, err := amounts(8<<30, 9<<30)
	require.NoError(t, err)
	assert.Equal(t, uint64(8<<30), total)
	assert.Equal(t, total, available, "the available amount is never more than the total")

	for _, tt := range [][2]uint64{{1<<60 + 1, 0}, {8 << 30, 1<<60 + 1}, {math.MaxUint64, math.MaxUint64}} {
		_, _, err := amounts(tt[0], tt[1])
		require.Error(t, err, "%d %d", tt[0], tt[1])
	}
	_, _, err = amounts(1<<60, 1<<60)
	require.NoError(t, err, "2^60 is the largest amount")
}
