package cgroup

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fixture opens a file captured from the kernel its directory names.
func fixture(t *testing.T, name string) *os.File {
	t.Helper()

	f, err := os.Open("testdata/" + name)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })

	return f
}

func TestParseProcCgroupFixtures(t *testing.T) {
	t.Parallel()

	const container = "/docker/9e660760d25a4e15f1902a1adc0951dad16e48511ae95ba0215015ed3e861d7e"

	tests := []struct {
		name string
		file string
		want ProcCgroup
	}{
		{"cgroup v1 container", "linux-5.4/cgroup.docker", ProcCgroup{Version: 1, Path: container}},
		// The hybrid layout of Ubuntu 20.04 has a 0:: line beside the line of the memory controller.
		{
			"hybrid node", "linux-5.4/cgroup.node",
			ProcCgroup{Version: 1, Path: "/user.slice/user-1000.slice/session-26.scope"},
		},
		{"cgroup v2 container", "linux-6.8/cgroup.docker", ProcCgroup{Version: 2, Path: "/"}},
		{
			"cgroup v2 node", "linux-6.8/cgroup.node",
			ProcCgroup{Version: 2, Path: "/user.slice/user-1000.slice/session-23.scope"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseProcCgroup(fixture(t, tt.file))
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseProcCgroup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want ProcCgroup
	}{
		{"a colon in a cgroup v1 path", "11:memory:/a:b/c\n", ProcCgroup{Version: 1, Path: "/a:b/c"}},
		{"a colon in a cgroup v2 path", "0::/a:b/c\n", ProcCgroup{Version: 2, Path: "/a:b/c"}},
		{"memory among several controllers", "6:memory,hugetlb:/x\n", ProcCgroup{Version: 1, Path: "/x"}},
		{"memory after the 0:: line", "0::/two\n6:memory:/one\n", ProcCgroup{Version: 1, Path: "/one"}},
		{"a controller whose name only starts with memory", "6:memoryfoo:/x\n", ProcCgroup{}},
		{"neither line", "1:name=systemd:/x\n3:cpu,cpuacct:/y\n", ProcCgroup{}},
		{"an empty file", "", ProcCgroup{}},
		{"no newline at the end", "0::/x", ProcCgroup{Version: 2, Path: "/x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseProcCgroup(strings.NewReader(tt.text))
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseProcCgroupErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
	}{
		{"a line with two fields", "0::/x\n11:memory\n"},
		{"a hierarchy ID that is not a number", "x:memory:/x\n"},
		{"an empty line in the middle", "0::/x\n\n11:memory:/y\n"},
		{"two lines of the memory controller", "11:memory:/x\n12:memory:/y\n"},
		{"two 0:: lines", "0::/x\n0::/y\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseProcCgroup(strings.NewReader(tt.text))
			require.Error(t, err)
		})
	}
}

// A line that may repeat is valid any number of times, so only the size makes this fail.
func TestParseProcCgroupTooLarge(t *testing.T) {
	t.Parallel()

	const line = "1:name=systemd:/x\n"

	_, err := ParseProcCgroup(strings.NewReader(strings.Repeat(line, maxProcCgroup/len(line)+1)))
	require.ErrorIs(t, err, errTooLarge)

	_, err = ParseProcCgroup(strings.NewReader(strings.Repeat(line, maxProcCgroup/len(line))))
	require.NoError(t, err)
}
