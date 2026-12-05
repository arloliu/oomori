package hostmem

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseMeminfoFixtures(t *testing.T) {
	t.Parallel()

	// Both files have lines without a unit, such as HugePages_Total.
	tests := []struct {
		file string
		want meminfo
	}{
		{"testdata/linux-5.4/meminfo", meminfo{totalKB: 4013944, availableKB: 2928744}},
		{"testdata/linux-6.8/meminfo", meminfo{totalKB: 4009848, availableKB: 3023764}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()

			f, err := os.Open(tt.file)
			require.NoError(t, err)
			t.Cleanup(func() { _ = f.Close() })

			got, err := parseMeminfo(f)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

// Only the two lines the formulas use are judged; these other lines are written by hand.
func TestParseMeminfoIgnoresOtherLines(t *testing.T) {
	t.Parallel()

	text := "MemTotal:        4013944 kB\n" +
		"VmallocTotal:   18446744073709551615 kB\n" +
		"HugePages_Total:       0\n" +
		"Odd: 1 MB\n" +
		"not a line of meminfo\n" +
		"MemAvailable:    2928744 kB\n"

	got, err := parseMeminfo(strings.NewReader(text))
	require.NoError(t, err)
	require.Equal(t, meminfo{totalKB: 4013944, availableKB: 2928744}, got)
}

// A missing line or another unit is an error, never 0.
func TestParseMeminfoErrors(t *testing.T) {
	t.Parallel()

	const total, available = "MemTotal:        4013944 kB\n", "MemAvailable:    2928744 kB\n"

	tests := []struct {
		name string
		text string
	}{
		{"an empty file", ""},
		{"no MemTotal", available},
		{"no MemAvailable", total},
		{"another unit", total + "MemAvailable:    2928744 MB\n"},
		{"no unit", total + "MemAvailable:    2928744\n"},
		{"no colon", total + "MemAvailable 2928744 kB\n"},
		{"a value that is not a number", "MemTotal:        many kB\n" + available},
		{"a negative value", "MemTotal:        -1 kB\n" + available},
		{"a value too large for uint64", "MemTotal:        18446744073709551616 kB\n" + available},
		{"a line twice", total + available + total},
		// Every line is valid, so only the size can make this fail.
		{"more than the bound", total + available + strings.Repeat("Bounce:                0 kB\n", maxMeminfo/28+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := parseMeminfo(strings.NewReader(tt.text))
			require.Error(t, err)
		})
	}
}

func TestMeminfoBytes(t *testing.T) {
	t.Parallel()

	const most = 1 << 50 // 2^60 bytes, in kB

	tests := []struct {
		name      string
		in        meminfo
		total     uint64
		available uint64
	}{
		{"the values of the Linux 5.4 guest", meminfo{totalKB: 4013944, availableKB: 2928744}, 4110278656, 2999033856},
		// The kernel estimates MemAvailable, and the room left must not exceed the memory there is.
		{"more available than total", meminfo{totalKB: 1000, availableKB: 1500}, 1024000, 1024000},
		{"nothing available", meminfo{totalKB: 1000}, 1024000, 0},
		{"2^60 bytes", meminfo{totalKB: most, availableKB: most}, 1 << 60, 1 << 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			total, available, err := tt.in.bytes()
			require.NoError(t, err)
			require.Equal(t, tt.total, total)
			require.Equal(t, tt.available, available)
		})
	}

	for _, in := range []meminfo{
		{totalKB: most + 1, availableKB: 1},
		{totalKB: most, availableKB: most + 1},
		// 2^54 kB is 2^64 bytes, which wraps to 0.
		{totalKB: 1 << 54, availableKB: 1},
		{totalKB: 1000, availableKB: 1 << 54},
		{totalKB: math.MaxUint64, availableKB: math.MaxUint64},
	} {
		_, _, err := in.bytes()
		require.Error(t, err, "%+v", in)
	}
}

func FuzzParseMeminfo(f *testing.F) {
	for _, name := range []string{"testdata/linux-5.4/meminfo", "testdata/linux-6.8/meminfo"} {
		data, err := os.ReadFile(name)
		require.NoError(f, err)
		f.Add(data)
	}
	f.Add([]byte("MemTotal: 1 kB\nMemAvailable: 1 MB\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		_, err := parseMeminfo(strings.NewReader(string(data)))
		if len(data) > maxMeminfo {
			require.Error(t, err)
		}
	})
}
