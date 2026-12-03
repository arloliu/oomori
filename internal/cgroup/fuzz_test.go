package cgroup

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// seed adds the fixtures and a few hand-written inputs to the corpus of a fuzz target.
func seed(f *testing.F, files []string, texts ...string) {
	f.Helper()

	for _, name := range files {
		data, err := os.ReadFile("testdata/" + name)
		require.NoError(f, err)
		f.Add(data)
	}
	for _, text := range texts {
		f.Add([]byte(text))
	}
}

// Every target checks two things: the parser does not panic, and input larger than its bound is an error.

func FuzzParseProcCgroup(f *testing.F) {
	seed(f, []string{"linux-5.4/cgroup.docker", "linux-5.4/cgroup.node", "linux-6.8/cgroup.docker", "linux-6.8/cgroup.node"},
		"11:memory:/a:b\n", "x:memory:/\n")

	f.Fuzz(func(t *testing.T, data []byte) {
		got, err := ParseProcCgroup(bytes.NewReader(data))
		if len(data) > maxProcCgroup {
			require.Error(t, err)
		}
		if err != nil {
			return
		}
		require.Contains(t, []int{0, 1, 2}, got.Version)
		if got.Version == 0 {
			require.Empty(t, got.Path)
		}
	})
}

func FuzzParseMountinfo(f *testing.F) {
	seed(f, []string{
		"linux-5.4/mountinfo.docker", "linux-5.4/mountinfo.node", "linux-6.8/mountinfo.docker",
		"linux-5.4/mountinfo.whole.docker", "linux-5.4/mountinfo.whole.node",
		"linux-6.8/mountinfo.whole.docker", "linux-6.8/mountinfo.whole.node",
	},
		`36 35 0:30 /a\040b /mnt/x\011y\134 rw shared:1 - cgroup2 cgroup2 rw`+"\n", "36 35 0:30 / /mnt rw - tmpfs  rw\n")

	f.Fuzz(func(t *testing.T, data []byte) {
		mounts, err := ParseMountinfo(bytes.NewReader(data))
		if len(data) > maxMountinfo {
			require.Error(t, err)
		}
		for _, m := range mounts {
			require.GreaterOrEqual(t, m.ID, 0)
			require.NotEmpty(t, m.FSType)
		}
	})
}

func FuzzParseMountID(f *testing.F) {
	seed(f, []string{"linux-5.4/fdinfo.node", "linux-6.8/fdinfo.node", "linux-6.17/fdinfo"}, "pos:\t0\nflags:\t0100000\nmnt_id:\t49\n", "mnt_id:\t-1\n", "mnt_id:\t2147483648\n")

	f.Fuzz(func(t *testing.T, data []byte) {
		id, err := ParseMountID(bytes.NewReader(data))
		if len(data) > maxFdinfo {
			require.Error(t, err)
		}
		require.GreaterOrEqual(t, id, 0)
	})
}

func FuzzParseStat(f *testing.F) {
	seed(f, []string{"linux-5.4/memory.stat", "linux-6.8/memory.stat"}, "inactive_file max\n", "inactive_file 1\ninactive_file 2\n")

	f.Fuzz(func(t *testing.T, data []byte) {
		values, err := ParseStat(bytes.NewReader(data), "inactive_file", "hierarchical_memory_limit")
		if len(data) > maxStat {
			require.Error(t, err)
		}
		if err == nil {
			require.Len(t, values, 2)
		}
	})
}

func FuzzParseNumber(f *testing.F) {
	seed(f, nil, "268435456\n", noLimitText+"\n", "max\n", "-1\n", "")

	f.Fuzz(func(t *testing.T, data []byte) {
		_, err := ParseNumber(bytes.NewReader(data))
		if len(data) > maxValue {
			require.Error(t, err)
		}
	})
}

func FuzzParseMax(f *testing.F) {
	seed(f, nil, "268435456\n", "max\n", "Max\n", "")

	f.Fuzz(func(t *testing.T, data []byte) {
		n, unlimited, err := ParseMax(bytes.NewReader(data))
		if len(data) > maxValue {
			require.Error(t, err)
		}
		if unlimited {
			require.NoError(t, err)
			require.Zero(t, n)
		}
	})
}

func FuzzParseUseHierarchy(f *testing.F) {
	seed(f, nil, "1\n", "0\n", "2\n", "")

	f.Fuzz(func(t *testing.T, data []byte) {
		on, err := ParseUseHierarchy(bytes.NewReader(data))
		if len(data) > maxValue {
			require.Error(t, err)
		}
		if err != nil {
			require.False(t, on)
		}
	})
}

func FuzzParseControllers(f *testing.F) {
	seed(f, []string{"linux-6.8/cgroup.controllers"}, "", "cpu\nmemory\n")

	f.Fuzz(func(t *testing.T, data []byte) {
		names, err := ParseControllers(bytes.NewReader(data))
		if len(data) > maxControllers {
			require.Error(t, err)
		}
		for _, name := range names {
			require.NotEmpty(t, name)
		}
	})
}

func FuzzParseTasks(f *testing.F) {
	f.Add([]byte("1\n7\n"))
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, data []byte) {
		found, err := ParseTasks(bytes.NewReader(data), 7)
		if len(data) > maxTasks {
			require.Error(t, err)
		}
		if found {
			require.NoError(t, err)
			// strconv.Atoi takes a sign and leading zeros, which the kernel does not write.
			require.Regexp(t, `(?m)^\+?0*7$`, string(data))
		}
	})
}
