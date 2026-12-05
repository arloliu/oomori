package cgroup

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// resolution returns a resolution whose levels have the given paths, the process's own first.
func resolution(path string, levels ...string) *Resolution {
	res := &Resolution{Version: 2, Path: path}
	for _, p := range levels {
		res.Levels = append(res.Levels, Level{Path: p})
	}

	return res
}

func TestLevelsLossRule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		baseline *Resolution
		now      *Resolution
		lost     bool
	}{
		{"no level shown", resolution("/a/b", "/a/b", "/a", "/"), resolution("/a/b"), true},
		{"an own level that gave no reading hidden", resolution("/a/b", "/a/b", "/a"), resolution("/a/b", "/a"), true},
		{
			"a tight parent hidden while another level appears", resolution("/a/b", "/a/b", "/a", "/"),
			resolution("/a/b/c", "/a/b/c", "/a/b", "/"), true,
		},
		{
			"a tight parent hidden while two levels appear", resolution("/a/b", "/a/b", "/a", "/"),
			resolution("/a/b/c/d", "/a/b/c/d", "/a/b/c", "/a/b", "/"), true,
		},
		{
			"a move under one parent, the parent now hidden", resolution("/p/x", "/p/x", "/p"),
			resolution("/p/y", "/p/y"), true,
		},
		{"a move to a hidden own level, the root readable", resolution("/a/b", "/a/b", "/"), resolution("/a/c", "/"), true},
		{"every level visible through another mount", resolution("/a/b", "/a/b", "/a"), resolution("/a/b", "/a/b", "/a"), false},
		{"a move to a visible sibling", resolution("/a/b", "/a/b", "/a"), resolution("/a/c", "/a/c", "/a"), false},
		{"nothing visible before or now", resolution("/a/b"), resolution("/a/b"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := &Levels{installed: tt.baseline}
			c.Commit()
			err := c.lost(tt.now)
			if tt.lost {
				require.ErrorIs(t, err, ErrLostLevel)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
