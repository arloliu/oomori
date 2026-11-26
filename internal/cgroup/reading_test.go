package cgroup

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadingWorkingSetAndHeadroom(t *testing.T) {
	t.Parallel()

	const big = MaxBytes

	tests := []struct {
		name       string
		reading    Reading
		workingSet uint64
		headroom   uint64
		limited    bool
	}{
		{"page cache is not used memory", Reading{Limited: true, Limit: 1000, Usage: 700, InactiveFile: 300}, 400, 600, true},
		// The two files are not read at the same instant.
		{"inactive file pages above the usage", Reading{Limited: true, Limit: 1000, Usage: 300, InactiveFile: 700}, 0, 1000, true},
		{"usage above a limit that was just lowered", Reading{Limited: true, Limit: 500, Usage: 900, InactiveFile: 100}, 800, 0, true},
		{"usage at the limit", Reading{Limited: true, Limit: 500, Usage: 500}, 500, 0, true},
		{"no limit, so no term", Reading{Usage: 700, InactiveFile: 300}, 400, 0, false},
		// Two large operands with a small difference give that difference, never 0.
		{"large operands", Reading{Limited: true, Limit: big, Usage: big - 4096}, big - 4096, 4096, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.workingSet, tt.reading.WorkingSet())
			headroom, limited := tt.reading.Headroom()
			require.Equal(t, tt.limited, limited)
			require.Equal(t, tt.headroom, headroom)
		})
	}
}

func TestCheckBytes(t *testing.T) {
	t.Parallel()

	require.NoError(t, CheckBytes("x", MaxBytes-1))
	require.NoError(t, CheckBytes("x", MaxBytes))
	require.Error(t, CheckBytes("x", MaxBytes+1))
}

// The limit of a cgroup v1 level is the lesser of its own and the hierarchical one, each tested for "no limit" first.
func TestLimitV1(t *testing.T) {
	t.Parallel()

	const (
		// What the kernel writes for no limit with 4 KiB pages (Linux 5.4) and, by the same rounding, with 64 KiB pages.
		none4K  = 9223372036854771712
		none64K = 9223372036854710272
		maxInt  = 9223372036854775807
	)

	tests := []struct {
		name         string
		own          uint64
		hierarchical uint64
		limit        uint64
		limited      bool
	}{
		{"both set, its own lower", 100, 200, 100, true},
		{"both set, the hierarchy lower", 200, 100, 100, true},
		{"only its own", 100, none4K, 100, true},
		{"only the hierarchy", none4K, 100, 100, true},
		{"neither, 4 KiB pages", none4K, none4K, 0, false},
		{"neither, 64 KiB pages", none64K, none64K, 0, false},
		{"neither, the largest int64", maxInt, maxInt, 0, false},
		{"the least value that means no limit", 1 << 62, 1 << 62, 0, false},
		{"a limit of 0", 0, none4K, 0, true},
		{"a limit of 2^60", MaxBytes, none4K, MaxBytes, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			limit, limited, err := limitV1(tt.own, tt.hierarchical)
			require.NoError(t, err)
			require.Equal(t, tt.limited, limited)
			require.Equal(t, tt.limit, limit)
		})
	}

	// Between 2^60 and "no limit" a number is neither, in either field.
	for _, v := range []uint64{MaxBytes + 1, 1<<62 - 1} {
		_, _, err := limitV1(v, none4K)
		require.Error(t, err)
		_, _, err = limitV1(100, v)
		require.Error(t, err)
	}
}
