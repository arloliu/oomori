package oomori

import (
	"fmt"
	"strconv"

	"github.com/arloliu/oomori/internal/cgroup"
)

const (
	// envLimit names the environment variable that holds an upper bound supplied by the caller.
	envLimit = "OOMORI_MEMORY_LIMIT"

	// maxSizeText is the longest size that is parsed, in bytes of text.
	// Leading zeros make a valid number of any length, so the text is bounded and not only the number.
	maxSizeText = 64
)

// units maps a unit, in lower case, to what it multiplies by.
// A unit with an i is a power of 1024 and one without is a power of 1000:
// the size is an upper bound, and the smaller reading of an ambiguous unit is the safe one.
var units = map[string]uint64{
	"": 1, "b": 1,
	"ki": 1 << 10, "kib": 1 << 10,
	"mi": 1 << 20, "mib": 1 << 20,
	"gi": 1 << 30, "gib": 1 << 30,
	"ti": 1 << 40, "tib": 1 << 40,
	"k": 1e3, "kb": 1e3,
	"m": 1e6, "mb": 1e6,
	"g": 1e9, "gb": 1e9,
	"t": 1e12, "tb": 1e12,
}

// parseSize parses a size: a whole number in base 10 with no sign or space, and optionally a unit after it.
// Units are B, Ki, Mi, Gi, Ti, K, M, G and T, the last eight also with a final B, without regard to case.
//
// Returns:
//   - uint64: the size in bytes, from 1 to 2^60
//   - error: an empty text, no number, a fraction, a sign, a space, an unknown unit,
//     a size of 0, or one above 2^60 bytes
func parseSize(s string) (uint64, error) {
	if len(s) > maxSizeText {
		return 0, fmt.Errorf("a size of %d characters is longer than %d", len(s), maxSizeText)
	}
	digits := 0
	for digits < len(s) && s[digits] >= '0' && s[digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return 0, fmt.Errorf("size %q does not start with a number", s)
	}
	n, err := strconv.ParseUint(s[:digits], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("size %q: %w", s, err)
	}
	multiplier, ok := units[lowerASCII(s[digits:])]
	if !ok {
		return 0, fmt.Errorf("size %q has the unknown unit %q", s, s[digits:])
	}
	if n == 0 {
		return 0, fmt.Errorf("size %q is 0", s)
	}
	// One comparison covers a product that overflows and one that is above 2^60.
	if n > cgroup.MaxBytes/multiplier {
		return 0, fmt.Errorf("size %q is above 2^60 bytes", s)
	}

	return n * multiplier, nil
}

// envBound returns the bound that the value of the environment variable gives.
// Unset and empty mean no bound, which is 0; anything else has to be a size.
func envBound(value string) (uint64, error) {
	if value == "" {
		return 0, nil
	}
	bound, err := parseSize(value)
	if err != nil {
		return 0, fmt.Errorf("%s is not a size: %w", envLimit, err)
	}

	return bound, nil
}

// lowerASCII lowers the letters A to Z and nothing else.
// The folding of package strings also maps the Kelvin sign to k, which is no unit here.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}

	return string(b)
}
