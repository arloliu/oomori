package oomori

import (
	"math"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarginIsTheTotalTimesPartsRoundedDown(t *testing.T) {
	t.Parallel()
	totals := []uint64{0, 100, 524288, 1999999, 268435456, 1 << 60}
	fractions := []float64{0, 0.15, 0.2, 0.29, 0.999999}
	for _, total := range totals {
		for _, f := range fractions {
			c, err := configure("", []Option{WithSafetyMargin(f)})
			require.NoError(t, err)
			// The expected value in exact arithmetic, apart from the code under test.
			want := new(big.Int).Mul(new(big.Int).SetUint64(total), new(big.Int).SetUint64(c.parts))
			want.Quo(want, big.NewInt(partsPerUnit))
			assert.Equal(t, want.Uint64(), margin(total, c.parts), "total %d, fraction %v", total, f)
		}
	}
}

func TestMarginRoundsTheFractionToPartsPerMillion(t *testing.T) {
	t.Parallel()
	for f, parts := range map[float64]uint64{0: 0, 0.15: 150000, 0.2: 200000, 0.29: 290000, 0.999999: 999999, 0.0000004: 0} {
		c, err := configure("", []Option{WithSafetyMargin(f)})
		require.NoError(t, err)
		assert.Equal(t, parts, c.parts, "fraction %v", f)
	}
}

func TestOptionsRefused(t *testing.T) {
	t.Parallel()
	tests := map[string][]Option{
		"interval of 0":          {WithInterval(0)},
		"negative interval":      {WithInterval(-time.Second)},
		"margin of 1":            {WithSafetyMargin(1)},
		"negative margin":        {WithSafetyMargin(-0.1)},
		"margin of NaN":          {WithSafetyMargin(math.NaN())},
		"margin rounding to 1":   {WithSafetyMargin(0.9999996)},
		"negative threshold":     {WithLargeThreshold(-1)},
		"low level of 1":         {WithLowLevel(1)},
		"negative low level":     {WithLowLevel(-0.1)},
		"low level of NaN":       {WithLowLevel(math.NaN())},
		"hysteresis of 1":        {WithLevelHysteresis(1)},
		"negative hysteresis":    {WithLevelHysteresis(-0.1)},
		"stale age of 0":         {WithStaleAge(0)},
		"stale age below one":    {WithInterval(time.Second), WithStaleAge(999 * time.Millisecond)},
		"unknown policy":         {WithStalePolicy(StalePolicy(7))},
		"bound of 0":             {WithMemoryLimit(0)},
		"bound above 2^60":       {WithMemoryLimit(1<<60 + 1)},
		"nil option":             {nil},
		"empty bound":            {WithMemoryLimitString("")},
		"max free gap of 0":      {WithMaxFreeGap(0)},
		"one valid, one invalid": {WithMemoryLimit(1 << 30), WithMemoryLimitString("1.5Gi")},
	}
	for name, opts := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := configure("", opts)
			require.ErrorIs(t, err, ErrInvalidConfig)
			_, err = newGuard(newHarness(1000).seams(), "", opts)
			require.ErrorIs(t, err, ErrInvalidConfig)
		})
	}
}

func TestOptionsStaleAgeFollowsTheInterval(t *testing.T) {
	t.Parallel()
	c, err := configure("", []Option{WithInterval(250 * time.Millisecond)})
	require.NoError(t, err)
	assert.Equal(t, 2500*time.Millisecond, c.staleAge)

	c, err = configure("", []Option{WithInterval(time.Second), WithStaleAge(time.Second)})
	require.NoError(t, err)
	assert.Equal(t, time.Second, c.staleAge, "a stale age of exactly one interval is accepted")

	// Ten intervals that do not fit a Duration: the product must not wrap to a short or a negative age.
	for _, d := range []time.Duration{math.MaxInt64, math.MaxInt64 / 2, 1 << 61, math.MaxInt64/10 + 1} {
		c, err = configure("", []Option{WithInterval(d)})
		require.NoError(t, err, "%v", d)
		assert.Equal(t, time.Duration(math.MaxInt64), c.staleAge, "%v", d)
	}
	c, err = configure("", []Option{WithInterval(math.MaxInt64 / 10)})
	require.NoError(t, err)
	assert.Equal(t, time.Duration(math.MaxInt64/10*10), c.staleAge, "the longest interval whose ten fit")
}

func TestBoundStringOption(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"", "1Gi"} {
		for _, size := range []string{"", "0", "1.5Gi", "512 Mi", "-1", "2Ei"} {
			_, err := configure(env, []Option{WithMemoryLimitString(size)})
			require.Error(t, err, "size %q beside the variable %q", size, env)
		}
	}
	c, err := configure("", []Option{WithMemoryLimitString("512Mi")})
	require.NoError(t, err)
	assert.Equal(t, uint64(512*mib), c.bound, "a valid string option applies beside an empty variable")

	c, err = configure("", nil)
	require.NoError(t, err)
	assert.Zero(t, c.bound, "an empty variable and no option give no bound")

	_, err = configure("0", nil)
	require.ErrorIs(t, err, ErrInvalidConfig)
	assert.Equal(t, 1, strings.Count(err.Error(), ErrInvalidConfig.Error()), "wrapped once: %v", err)
}

func TestBoundIsTheLeastOfEvery(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  string
		opts []Option
		want uint64
	}{
		{"bytes then string", "", []Option{WithMemoryLimit(700 * mib), WithMemoryLimitString("600Mi")}, 600 * mib},
		{"string then bytes", "", []Option{WithMemoryLimitString("600Mi"), WithMemoryLimit(700 * mib)}, 600 * mib},
		{"the variable lowest", "500Mi", []Option{WithMemoryLimit(700 * mib)}, 500 * mib},
		{"an option lowest", "900Mi", []Option{WithMemoryLimit(700 * mib)}, 700 * mib},
		{"the variable alone", "800Mi", nil, 800 * mib},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(8 * gib)
			// The process uses 100 MiB of the machine.
			h.setHost(8*gib - 100*mib)
			g, err := newGuard(h.seams(), tt.env, append([]Option{WithSafetyMargin(0)}, tt.opts...))
			require.NoError(t, err)
			t.Cleanup(func() { _ = g.Close() })

			assert.Equal(t, tt.want, g.cfg.bound)
			assert.Equal(t, tt.want, g.Stats().Total)
			assert.Equal(t, int64(tt.want-100*mib), g.Available(), "never more room than the bound allows") //nolint:gosec // test values
			assert.Equal(t, TightestBound, g.Stats().Tightest)
		})
	}
}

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
		require.ErrorIs(t, err, ErrInvalidConfig, "%q", value)
	}
}
