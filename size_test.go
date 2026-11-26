package oomori

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		want uint64
	}{
		// What the Kubernetes downward API writes.
		{"536870912", 536870912},
		{"1024", 1024}, {"1024B", 1024}, {"1024b", 1024}, {"1Ki", 1024}, {"1KiB", 1024},
		{"512Mi", 536870912}, {"512MiB", 536870912}, {"512mib", 536870912}, {"512MIB", 536870912},
		{"512M", 512000000}, {"512MB", 512000000}, {"512m", 512000000}, {"512mB", 512000000},
		{"1K", 1000}, {"1kb", 1000}, {"2G", 2000000000}, {"2GB", 2000000000}, {"3T", 3000000000000}, {"3tb", 3000000000000},
		{"2Gi", 2147483648}, {"2gib", 2147483648}, {"1Ti", 1 << 40}, {"1TiB", 1 << 40},
		{"0512Mi", 536870912},
		{"1", 1},
		// 2^60 bytes is the most.
		{"1152921504606846976", 1 << 60}, {"1048576Ti", 1 << 60}, {"1073741824Gi", 1 << 60},
		{"1152921T", 1152921000000000000},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			t.Parallel()

			got, err := parseSize(tt.text)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseSizeErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
	}{
		{"empty", ""},
		{"zero", "0"}, {"zero with a unit", "0B"}, {"zero of a larger unit", "0Mi"}, {"two zeros", "00"},
		{"a negative number", "-1"}, {"a sign", "+1"}, {"a sign with a unit", "-512Mi"},
		{"a word", "lots"}, {"a unit alone", "Mi"}, {"only a B", "B"},
		{"a unit not in the table", "1Pi"}, {"an exa", "1E"}, {"bits", "1Mib1"}, {"a doubled unit", "1MiMi"}, {"iB alone", "1iB"},
		{"a space before", " 512Mi"}, {"a space after", "512Mi "}, {"a space inside", "512 Mi"}, {"a newline after", "512Mi\n"},
		{"a fraction", "1.5Gi"}, {"a comma", "1,5Gi"}, {"an exponent", "1e9"}, {"hexadecimal", "0x10"}, {"an underscore", "1_000"},
		{"trailing characters", "512Mi!"}, {"a unit before the number", "Mi512"},
		{"above 2^60", "1152921504606846977"}, {"above 2^60 with a unit", "1048577Ti"},
		{"above 2^60 by a power of 1000", "1152922T"},
		{"a product that overflows uint64", "16777216Ti"},
		{"digits that overflow uint64", "18446744073709551616"}, {"digits that overflow, with a unit", "99999999999999999999Ki"},
		// The Kelvin sign folds to k under the case folding of Unicode; it is no unit here.
		{"the Kelvin sign", "512K"}, {"the Kelvin sign before i", "512Ki"},
		{"digits of another script", "١٢"},
		{"longer than the cap", strings.Repeat("0", maxSizeText) + "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := parseSize(tt.text)
			require.Error(t, err)
		})
	}
}

// Leading zeros are a valid number, so only the length makes the longer text fail.
func TestParseSizeLength(t *testing.T) {
	t.Parallel()

	got, err := parseSize(strings.Repeat("0", maxSizeText-1) + "7")
	require.NoError(t, err)
	require.Equal(t, uint64(7), got)

	_, err = parseSize(strings.Repeat("0", maxSizeText) + "7")
	require.Error(t, err)
}

// Only the variable reads empty as "no bound"; the parser of a size does not.
func TestEnvBound(t *testing.T) {
	t.Parallel()

	bound, err := envBound("")
	require.NoError(t, err)
	require.Zero(t, bound)

	bound, err = envBound("512Mi")
	require.NoError(t, err)
	require.Equal(t, uint64(536870912), bound)

	for _, value := range []string{"0", "-1", "lots", "1152921504606846977", "18446744073709551616", " "} {
		_, err = envBound(value)
		require.ErrorContains(t, err, "OOMORI_MEMORY_LIMIT", "%q", value)
	}
}

func FuzzParseSize(f *testing.F) {
	for _, text := range []string{"536870912", "512Mi", "512mib", "512M", "0", "1.5Gi", "16777216Ti", "512K", ""} {
		f.Add(text)
	}

	f.Fuzz(func(t *testing.T, text string) {
		got, err := parseSize(text)
		if len(text) > maxSizeText {
			require.Error(t, err)
		}
		if err != nil {
			return
		}
		require.Positive(t, got)
		require.LessOrEqual(t, got, uint64(1<<60))
	})
}
