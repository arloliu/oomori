package oomori

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup"
)

const (
	mib = 1 << 20
	gib = 1 << 30
)

// limited returns the reading of a level with a limit.
func limited(limit, usage, inactiveFile uint64) cgroup.Reading {
	return cgroup.Reading{Limited: true, Limit: limit, Usage: usage, InactiveFile: inactiveFile}
}

// noLimitLevel returns the reading of a level without one.
func noLimitLevel(usage uint64) cgroup.Reading {
	return cgroup.Reading{Usage: usage}
}

// The expected numbers are worked out by hand from the equations of the design, not by the code under test.
func TestTermsTotalAndAvailable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		terms     terms
		total     uint64
		available uint64
	}{
		{"no cgroup level", terms{hostTotal: 8 * gib, hostAvailable: 6 * gib}, 8 * gib, 6 * gib},
		{
			"every level unlimited",
			terms{levels: []cgroup.Reading{noLimitLevel(100 * mib), noLimitLevel(3 * gib)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			8 * gib, 6 * gib,
		},
		{
			"a limit above the memory of the machine",
			terms{levels: []cgroup.Reading{limited(16*gib, 1*gib, 0)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			8 * gib, 6 * gib,
		},
		{
			"the limit of the leaf",
			terms{levels: []cgroup.Reading{limited(2*gib, 500*mib, 0)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			2 * gib, 2*gib - 500*mib,
		},
		{
			"an ancestor with a lower limit than the leaf",
			terms{levels: []cgroup.Reading{limited(2*gib, 100*mib, 0), limited(1*gib, 200*mib, 0)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			1 * gib, 1*gib - 200*mib,
		},
		{
			"a host tighter than every cgroup",
			terms{levels: []cgroup.Reading{limited(4*gib, 100*mib, 0)}, hostTotal: 8 * gib, hostAvailable: 300 * mib},
			4 * gib, 300 * mib,
		},
		// The leaf has the lower limit, and its parent the lesser room: the least room wins.
		{
			"a parent with a higher limit and less room",
			terms{levels: []cgroup.Reading{limited(1*gib, 100*mib, 0), limited(2*gib, 2*gib-50*mib, 0)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			1 * gib, 50 * mib,
		},
		{
			"page cache is not used memory",
			terms{levels: []cgroup.Reading{limited(1*gib, 900*mib, 700*mib)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			1 * gib, 1*gib - 200*mib,
		},
		{
			"usage above the limit",
			terms{levels: []cgroup.Reading{limited(1*gib, 1*gib+5*mib, 0)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			1 * gib, 0,
		},
		{
			"inactive file pages above the usage",
			terms{levels: []cgroup.Reading{limited(1*gib, 100*mib, 300*mib)}, hostTotal: 8 * gib, hostAvailable: 6 * gib},
			1 * gib, 1 * gib,
		},
		// cgroup v1: the leaf reports the limit of its parent, and each level is judged on its own usage.
		{
			"an unlimited leaf under a limited parent on cgroup v1",
			terms{
				levels:    []cgroup.Reading{limited(512*mib, 100*mib, 0), limited(512*mib, 400*mib, 0), noLimitLevel(3 * gib)},
				hostTotal: 8 * gib, hostAvailable: 6 * gib,
			},
			512 * mib, 112 * mib,
		},
		{
			"two large operands with a small difference",
			terms{levels: []cgroup.Reading{limited(1<<60, 1<<60-4096, 0)}, hostTotal: 1 << 60, hostAvailable: 1 << 60},
			1 << 60, 4096,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.total, tt.terms.total())
			require.Equal(t, tt.available, tt.terms.rawAvailable())
			require.LessOrEqual(t, tt.terms.rawAvailable(), tt.terms.total())
		})
	}
}

// A bound is one more term of the total, and for the available amount one more level
// whose usage is that of the lowest level that gave a reading.
func TestTermsBound(t *testing.T) {
	t.Parallel()

	leaf := []cgroup.Reading{limited(1*gib, 400*mib, 0)}

	tests := []struct {
		name      string
		terms     terms
		total     uint64
		available uint64
	}{
		// The example of the design: the total is capped at the bound, and the available amount is not the bound.
		{
			"900 MiB available, a bound of 500 MiB, a working set of 400 MiB",
			terms{levels: []cgroup.Reading{limited(1300*mib, 400*mib, 0)}, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 500 * mib},
			500 * mib, 100 * mib,
		},
		{"a bound below the limit", terms{levels: leaf, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 600 * mib}, 600 * mib, 200 * mib},
		{"a bound equal to the limit", terms{levels: leaf, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 1 * gib}, 1 * gib, 624 * mib},
		// A bound never raises a limit that was read.
		{"a bound above the limit", terms{levels: leaf, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 2 * gib}, 1 * gib, 624 * mib},
		{"a bound below the usage", terms{levels: leaf, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 300 * mib}, 300 * mib, 0},
		{
			"a bound over a level without a limit",
			terms{levels: []cgroup.Reading{noLimitLevel(900 * mib)}, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 1 * gib},
			1 * gib, 124 * mib,
		},
		// The own level gave no reading, so the usage is that of the nearest level above it.
		{
			"the usage of the nearest level that gave a reading",
			terms{levels: []cgroup.Reading{noLimitLevel(700 * mib), noLimitLevel(3 * gib)}, hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 1 * gib},
			1 * gib, 324 * mib,
		},
		// No level gave a reading: the usage is the used memory of the whole machine.
		{"no reading at all", terms{hostTotal: 8 * gib, hostAvailable: 6 * gib, bound: 3 * gib}, 3 * gib, 1 * gib},
		{"no reading, the machine all available", terms{hostTotal: 8 * gib, hostAvailable: 8 * gib, bound: 3 * gib}, 3 * gib, 3 * gib},
		{"no reading, a host tighter than the bound", terms{hostTotal: 8 * gib, hostAvailable: 100 * mib, bound: 9 * gib}, 8 * gib, 100 * mib},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.total, tt.terms.total())
			require.Equal(t, tt.available, tt.terms.rawAvailable())
			require.LessOrEqual(t, tt.terms.rawAvailable(), tt.terms.total())
		})
	}
}

// A platform without cgroups: the machine and the bound, with the machine's used memory against the bound.
func TestHostTerms(t *testing.T) {
	t.Parallel()
	host := func() (uint64, uint64, error) { return 16 * gib, 10 * gib, nil }
	noLevels := func() ([]cgroup.Reading, error) { return nil, nil }

	tm, err := readTerms(noLevels, host, "")
	require.NoError(t, err)
	assert.Equal(t, uint64(16*gib), tm.total())
	assert.Equal(t, uint64(10*gib), tm.rawAvailable())

	tm, err = readTerms(noLevels, host, "8Gi")
	require.NoError(t, err)
	assert.Equal(t, uint64(8*gib), tm.total())
	assert.Equal(t, uint64(2*gib), tm.rawAvailable(), "the bound less the 6 GiB the machine uses")

	_, err = readTerms(noLevels, func() (uint64, uint64, error) { panic("read before the bound was checked") }, "0")
	require.ErrorIs(t, err, ErrInvalidConfig)
	assert.Equal(t, 1, strings.Count(err.Error(), ErrInvalidConfig.Error()), "wrapped once: %v", err)

	errHost := errors.New("no reading")
	_, err = readTerms(noLevels, func() (uint64, uint64, error) { return 0, 0, errHost }, "")
	require.ErrorIs(t, err, errHost)
	require.NotErrorIs(t, err, ErrInvalidConfig)
}
