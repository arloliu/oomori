package cgroup

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The largest number a cgroup v1 limit file holds: no limit, with 4 KiB pages (Linux 5.4).
const noLimitText = "9223372036854771712"

func TestParseStatFixtures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		file string
		keys []string
		want []uint64
	}{
		{
			"the keys of cgroup v1", "linux-5.4/memory.stat",
			[]string{"total_inactive_file", "hierarchical_memory_limit"}, []uint64{0, 268435456},
		},
		// rss is also the start of rss_huge and the end of total_rss.
		{"a key is a whole word", "linux-5.4/memory.stat", []string{"rss", "total_active_anon"}, []uint64{405504, 270336}},
		{"the key of cgroup v2", "linux-6.8/memory.stat", []string{"inactive_file"}, []uint64{0}},
		{"the order asked for", "linux-6.8/memory.stat", []string{"slab", "anon"}, []uint64{436280, 409600}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseStat(fixture(t, tt.file), tt.keys...)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

// A node with swap accounting is reported to have the first of these lines (read, not captured).
// A line the formulas do not use is not judged.
func TestParseStatIgnoresOtherLines(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/linux-5.4/memory.stat")
	require.NoError(t, err)
	text := string(data) + "hierarchical_memsw_limit " + noLimitText + "\nnot a line of memory.stat\nkey -5\n"

	got, err := ParseStat(strings.NewReader(text), "hierarchical_memory_limit")
	require.NoError(t, err)
	require.Equal(t, []uint64{268435456}, got)
}

// A key that a formula needs is never taken as 0 when the file lacks it.
func TestParseStatErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		key  string
	}{
		{"a key the file lacks", "cache 0\nrss 4096\n", "inactive_file"},
		{"an empty file", "", "inactive_file"},
		{"a key with no value", "cache 0\ninactive_file\n", "inactive_file"},
		{"a value that is not a number", "inactive_file max\n", "inactive_file"},
		{"a negative value", "inactive_file -4096\n", "inactive_file"},
		{"a value too large for uint64", "inactive_file 18446744073709551616\n", "inactive_file"},
		{"two values", "inactive_file 1 2\n", "inactive_file"},
		{"a key twice", "inactive_file 1\ninactive_file 2\n", "inactive_file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseStat(strings.NewReader(tt.text), tt.key)
			require.Error(t, err)
		})
	}
}

func TestParseNumber(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want uint64
	}{
		// memory.limit_in_bytes of a container limited to 256 MiB (Linux 5.4).
		{"a limit", "268435456\n", 268435456},
		{"no limit on cgroup v1", noLimitText + "\n", 9223372036854771712},
		{"zero", "0\n", 0},
		{"the largest uint64", "18446744073709551615\n", 18446744073709551615},
		{"no newline at the end", "4096", 4096},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseNumber(strings.NewReader(tt.text))
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

// A file that does not hold one number is an error, never 0 and never "no limit".
func TestParseNumberErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
	}{
		{"an empty file", ""},
		{"only a newline", "\n"},
		{"the word of cgroup v2", "max\n"},
		{"a negative number", "-1\n"},
		{"a sign", "+1\n"},
		{"a space before", " 1\n"},
		{"two numbers", "1 2\n"},
		{"two lines", "1\n2\n"},
		{"too large for uint64", "18446744073709551616\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParseNumber(strings.NewReader(tt.text))
			require.Error(t, err)
		})
	}
}

func TestParseMax(t *testing.T) {
	t.Parallel()

	// memory.max of a container without a limit, and of one limited to 256 MiB (Linux 6.8).
	n, unlimited, err := ParseMax(strings.NewReader("max\n"))
	require.NoError(t, err)
	require.True(t, unlimited)
	require.Zero(t, n)

	n, unlimited, err = ParseMax(strings.NewReader("268435456\n"))
	require.NoError(t, err)
	require.False(t, unlimited)
	require.Equal(t, uint64(268435456), n)

	for _, text := range []string{"", "Max\n", "max 1\n", "-1\n"} {
		_, _, err = ParseMax(strings.NewReader(text))
		require.Error(t, err, "%q", text)
	}
}

func TestParseUseHierarchy(t *testing.T) {
	t.Parallel()

	// memory.use_hierarchy reads 1 at every level under systemd (Linux 5.4).
	on, err := ParseUseHierarchy(strings.NewReader("1\n"))
	require.NoError(t, err)
	require.True(t, on)

	on, err = ParseUseHierarchy(strings.NewReader("0\n"))
	require.NoError(t, err)
	require.False(t, on)

	// Anything else is an error: an unreadable setting is never taken as hierarchical accounting.
	for _, text := range []string{"", "2\n", "yes\n", "01\n"} {
		_, err = ParseUseHierarchy(strings.NewReader(text))
		require.Error(t, err, "%q", text)
	}
}

func TestParseControllers(t *testing.T) {
	t.Parallel()

	got, err := ParseControllers(fixture(t, "linux-6.8/cgroup.controllers"))
	require.NoError(t, err)
	require.Equal(t, []string{"cpuset", "cpu", "io", "memory", "hugetlb", "pids", "rdma", "misc"}, got)

	// A cgroup with no controller enabled is expected to have an empty file (unverified).
	for _, text := range []string{"", "\n"} {
		got, err = ParseControllers(strings.NewReader(text))
		require.NoError(t, err)
		require.Empty(t, got)
	}

	_, err = ParseControllers(strings.NewReader("cpu\nmemory\n"))
	require.Error(t, err)

	// A name with a control character in it is not another controller: the file is refused.
	for _, text := range []string{"cpu mem\x00ory\n", "cpu\tmemory\n", "cpu memory\x7f\n"} {
		_, err = ParseControllers(strings.NewReader(text))
		require.Error(t, err, "%q", text)
	}
}

func TestParseTasks(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{"": false, "1\n": false, "7\n": true, "1\n7\n9\n": true, "1\n9": false} {
		got, err := ParseTasks(strings.NewReader(text), 7)
		require.NoError(t, err, "%q", text)
		require.Equal(t, want, got, "%q", text)
	}
	for _, text := range []string{"\n", "7\n\n", "x\n", "0\n", "-7\n", " 7\n", "1\n7 \n"} {
		_, err := ParseTasks(strings.NewReader(text), 7)
		require.Error(t, err, "%q", text)
	}
	_, err := ParseTasks(strings.NewReader(strings.Repeat("1234567\n", maxTasks/8+1)), 7)
	require.ErrorIs(t, err, errTooLarge)
}

// Each input is valid but for its size:
// spaces and names that repeat for cgroup.controllers, lines of another key for memory.stat,
// and for the files of one value a text that is valid once it is cut at the bound.
func TestLevelFilesTooLarge(t *testing.T) {
	t.Parallel()

	_, err := ParseStat(strings.NewReader(strings.Repeat("cache 0\n", maxStat/8+1)+"inactive_file 1\n"), "inactive_file")
	require.ErrorIs(t, err, errTooLarge)

	_, err = ParseNumber(strings.NewReader(strings.Repeat("0", maxValue) + "1\n"))
	require.ErrorIs(t, err, errTooLarge)

	_, _, err = ParseMax(strings.NewReader("max" + strings.Repeat("\n", maxValue)))
	require.ErrorIs(t, err, errTooLarge)

	_, err = ParseUseHierarchy(strings.NewReader("1" + strings.Repeat("\n", maxValue)))
	require.ErrorIs(t, err, errTooLarge)

	_, err = ParseControllers(strings.NewReader(strings.Repeat("cpu ", maxControllers/4+1) + "\n"))
	require.ErrorIs(t, err, errTooLarge)
}
