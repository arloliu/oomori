package cgroup

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// byID returns the mount with the given ID.
func byID(t *testing.T, mounts []Mount, id int) Mount {
	t.Helper()

	for _, m := range mounts {
		if m.ID == id {
			return m
		}
	}
	require.Failf(t, "no such mount", "ID %d", id)

	return Mount{}
}

// The mountinfo fixtures hold the cgroup lines of the file only, which is what the guests recorded.
func TestParseMountinfoFixtures(t *testing.T) {
	t.Parallel()

	const container = "/docker/9e660760d25a4e15f1902a1adc0951dad16e48511ae95ba0215015ed3e861d7e"

	tests := []struct {
		name  string
		file  string
		count int
		want  Mount
	}{
		{
			"cgroup v1 container", "linux-5.4/mountinfo.docker", 13,
			Mount{ID: 3001, Root: container, Point: "/sys/fs/cgroup/memory", FSType: "cgroup", Options: "rw,memory"},
		},
		{
			"hybrid node, the memory controller", "linux-5.4/mountinfo.node", 14,
			Mount{ID: 49, Root: "/", Point: "/sys/fs/cgroup/memory", FSType: "cgroup", Options: "rw,memory"},
		},
		{
			"hybrid node, the cgroup v2 mount", "linux-5.4/mountinfo.node", 14,
			Mount{ID: 36, Root: "/", Point: "/sys/fs/cgroup/unified", FSType: "cgroup2", Options: "rw,nsdelegate"},
		},
		{
			"hybrid node, two controllers on one mount", "linux-5.4/mountinfo.node", 14,
			Mount{ID: 41, Root: "/", Point: "/sys/fs/cgroup/cpu,cpuacct", FSType: "cgroup", Options: "rw,cpu,cpuacct"},
		},
		// This line has no optional field before the separator.
		{
			"cgroup v2 container", "linux-6.8/mountinfo.docker", 1,
			Mount{ID: 1691, Root: "/", Point: "/sys/fs/cgroup", FSType: "cgroup2", Options: "rw"},
		},
		{
			"cgroup v2 node", "linux-6.8/mountinfo.node", 1,
			Mount{ID: 33, Root: "/", Point: "/sys/fs/cgroup", FSType: "cgroup2", Options: "rw"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mounts, err := ParseMountinfo(fixture(t, tt.file))
			require.NoError(t, err)
			require.Len(t, mounts, tt.count)
			require.Equal(t, tt.want, byID(t, mounts, tt.want.ID))
		})
	}
}

// These lines are written by hand, in the form show_mountinfo of the kernel gives them.
func TestParseMountinfo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		line string
		want Mount
	}{
		{
			"escaped space, tab, newline and backslash",
			`36 35 0:30 /a\040b /mnt/x\011y\012z\134w rw - cgroup2 cgroup2 rw`,
			Mount{ID: 36, Root: "/a b", Point: "/mnt/x\ty\nz\\w", FSType: "cgroup2", Options: "rw"},
		},
		{
			"a backslash that starts no escape is kept",
			`36 35 0:30 / /mnt/a\9b\04 rw - cgroup2 cgroup2 rw`,
			Mount{ID: 36, Root: "/", Point: `/mnt/a\9b\04`, FSType: "cgroup2", Options: "rw"},
		},
		{
			"several optional fields",
			"36 35 0:30 / /mnt rw shared:1 master:2 propagate_from:3 - cgroup cgroup rw,memory",
			Mount{ID: 36, Root: "/", Point: "/mnt", FSType: "cgroup", Options: "rw,memory"},
		},
		{
			"an empty mount source",
			"36 35 0:30 / /mnt rw - tmpfs  rw,size=4k",
			Mount{ID: 36, Root: "/", Point: "/mnt", FSType: "tmpfs", Options: "rw,size=4k"},
		},
		{
			"a space in the options of the file system",
			"36 35 0:30 / /mnt rw - fuse.x src rw,name=a b",
			Mount{ID: 36, Root: "/", Point: "/mnt", FSType: "fuse.x", Options: "rw,name=a b"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mounts, err := ParseMountinfo(strings.NewReader(tt.line + "\n"))
			require.NoError(t, err)
			require.Equal(t, []Mount{tt.want}, mounts)
		})
	}
}

func TestParseMountinfoEmpty(t *testing.T) {
	t.Parallel()

	mounts, err := ParseMountinfo(strings.NewReader(""))
	require.NoError(t, err)
	require.Empty(t, mounts)
}

// A line that cannot be parsed is an error, never a mount left out:
// a cgroup mount that goes missing would leave only the terms of the host.
func TestParseMountinfoErrors(t *testing.T) {
	t.Parallel()

	const good = "36 35 0:30 / /mnt rw - cgroup2 cgroup2 rw\n"

	tests := []struct {
		name string
		text string
	}{
		{"no separator", good + "37 35 0:31 / /mnt2 rw cgroup2 cgroup2 rw\n"},
		{"too few fields before the separator", good + "37 35 0:31 / /mnt2 - cgroup2 cgroup2 rw\n"},
		{"a mount ID that is not a number", good + "x 35 0:31 / /mnt2 rw - cgroup2 cgroup2 rw\n"},
		{"a negative mount ID", good + "-37 35 0:31 / /mnt2 rw - cgroup2 cgroup2 rw\n"},
		{"a mount ID too large for an int", good + "2147483648 35 0:31 / /mnt2 rw - cgroup2 cgroup2 rw\n"},
		{"no mount source and no options", good + "37 35 0:31 / /mnt2 rw - cgroup2\n"},
		{"no options", good + "37 35 0:31 / /mnt2 rw - cgroup2 cgroup2\n"},
		{"an empty line in the middle", good + "\n" + good},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseMountinfo(strings.NewReader(tt.text))
			require.Error(t, err)
		})
	}
}

func TestParseMountID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want int
	}{
		// Written by hand, not captured.
		// That the file has a mnt_id line with these IDs is measured on Linux 5.4 and 6.8;
		// the lines around it are unverified there, and the second form is that of the 6.17 fixture.
		{"three lines", "pos:\t0\nflags:\t0100000\nmnt_id:\t49\n", 49},
		{"an inode line after it", "pos:\t0\nflags:\t0100000\nmnt_id:\t33\nino:\t1\n", 33},
		{"the largest ID", "mnt_id:\t2147483647\n", 2147483647},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseMountID(strings.NewReader(tt.text))
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseMountIDFixture(t *testing.T) {
	t.Parallel()

	got, err := ParseMountID(fixture(t, "linux-6.17/fdinfo"))
	require.NoError(t, err)
	require.Equal(t, 1225, got)
}

// An ID that cannot be read is an error: it is never taken to mean that a level is not visible.
func TestParseMountIDErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
	}{
		{"no mnt_id line", "pos:\t0\nflags:\t0100000\n"},
		{"an empty file", ""},
		{"an ID that is not a number", "pos:\t0\nmnt_id:\tabc\n"},
		{"an empty ID", "mnt_id:\t\n"},
		{"a negative ID", "mnt_id:\t-1\n"},
		{"an ID too large for an int", "mnt_id:\t2147483648\n"},
		{"an ID too large for any integer", "mnt_id:\t99999999999999999999999\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseMountID(strings.NewReader(tt.text))
			require.Error(t, err)
		})
	}
}

// Every line is valid, so only the size makes these fail.
func TestParseMountinfoTooLarge(t *testing.T) {
	t.Parallel()

	const line = "36 35 0:30 / /mnt rw - cgroup2 cgroup2 rw\n"

	_, err := ParseMountinfo(strings.NewReader(strings.Repeat(line, maxMountinfo/len(line)+1)))
	require.ErrorIs(t, err, errTooLarge)

	mounts, err := ParseMountinfo(strings.NewReader(strings.Repeat(line, maxMountinfo/len(line))))
	require.NoError(t, err)
	require.Len(t, mounts, maxMountinfo/len(line))
}

func TestParseMountIDTooLarge(t *testing.T) {
	t.Parallel()

	const line = "pos:\t0\n"

	_, err := ParseMountID(strings.NewReader(strings.Repeat(line, maxFdinfo/len(line)+1) + "mnt_id:\t49\n"))
	require.ErrorIs(t, err, errTooLarge)

	id, err := ParseMountID(strings.NewReader(strings.Repeat(line, maxFdinfo/len(line)-2) + "mnt_id:\t49\n"))
	require.NoError(t, err)
	require.Equal(t, 49, id)
}
