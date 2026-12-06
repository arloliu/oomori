package cgroup

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup/cgrouptest"
)

func mustRead(t *testing.T, tr *cgrouptest.Tree) []Reading {
	t.Helper()

	readings, err := mustResolve(t, tr).Read()
	require.NoError(t, err)

	return readings
}

// The values the guests recorded in a container limited to 256 MiB.
func TestReadMeasuredContainers(t *testing.T) {
	t.Parallel()

	t.Run("cgroup v1, Linux 5.4", func(t *testing.T) {
		t.Parallel()

		tr := cgrouptest.New(t, text(t, "linux-5.4/cgroup.docker"), text(t, "linux-5.4/mountinfo.docker"))
		tr.V1Level("/sys/fs/cgroup/memory", "268435456", "3125248", text(t, "linux-5.4/memory.stat")).On("/sys/fs/cgroup/memory", 3001)

		const path = "/docker/9e660760d25a4e15f1902a1adc0951dad16e48511ae95ba0215015ed3e861d7e"
		require.Equal(t, []Reading{{Path: path, Limited: true, Limit: 268435456, Usage: 3125248}}, mustRead(t, tr))
	})

	t.Run("cgroup v2, Linux 6.8", func(t *testing.T) {
		t.Parallel()

		tr := cgrouptest.New(t, text(t, "linux-6.8/cgroup.docker"), text(t, "linux-6.8/mountinfo.docker"))
		tr.V2Level("/sys/fs/cgroup", "268435456", "2043904", text(t, "linux-6.8/memory.stat")).On("/sys/fs/cgroup", 1691)

		require.Equal(t, []Reading{{Path: "/", Limited: true, Limit: 268435456, Usage: 2043904}}, mustRead(t, tr))
	})
}

// Every level is read with its own usage, and a level without memory files gives no reading.
func TestReadEveryLevel(t *testing.T) {
	t.Parallel()

	t.Run("cgroup v2", func(t *testing.T) {
		t.Parallel()

		tr := cgrouptest.New(t, v2Path, v2Mount).On("/cg", 36)
		tr.File("/cg/cgroup.controllers", "cpu io memory\n")
		tr.V2Level("/cg/a", "536870912", "8192", "inactive_file 4096\n").V2Level("/cg/a/b", "max", "4096", "inactive_file 1024\n")

		require.Equal(t, []Reading{
			{Path: "/a/b", Usage: 4096, InactiveFile: 1024},
			{Path: "/a", Limited: true, Limit: 536870912, Usage: 8192, InactiveFile: 4096},
		}, mustRead(t, tr))
	})

	t.Run("cgroup v1", func(t *testing.T) {
		t.Parallel()

		// The leaf has no limit of its own and reports that of its parent in hierarchical_memory_limit.
		const none = "9223372036854771712"
		tr := cgrouptest.New(t, v1Path, v1Mount).On("/cg", 49)
		tr.V1Level("/cg", none, "16384", "total_inactive_file 2048\nhierarchical_memory_limit "+none+"\n")
		tr.V1Level("/cg/a", "536870912", "8192", "total_inactive_file 4096\nhierarchical_memory_limit 536870912\n")
		tr.V1Level("/cg/a/b", none, "4096", "total_inactive_file 1024\nhierarchical_memory_limit 536870912\n")

		require.Equal(t, []Reading{
			{Path: "/a/b", Limited: true, Limit: 536870912, Usage: 4096, InactiveFile: 1024},
			{Path: "/a", Limited: true, Limit: 536870912, Usage: 8192, InactiveFile: 4096},
			{Path: "/", Usage: 16384, InactiveFile: 2048},
		}, mustRead(t, tr))
	})
}

// A file covered by a bind mount is never read: the values come from the mount that shows the level intact.
func TestReadSkipsCoveredFiles(t *testing.T) {
	t.Parallel()

	for _, mountinfo := range []string{v2Mount + v2Second, v2Second + v2Mount} {
		tr := v2Tree(cgrouptest.New(t, v2Path, mountinfo), "/cg", "/cg2").On("/cg", 36).On("/cg2", 38)
		tr.File("/cg/a/b/memory.max", "max\n").On("/cg/a/b/memory.max", 99)

		readings := mustRead(t, tr)
		require.Equal(t, Reading{Path: "/a/b", Limited: true, Limit: 268435456, Usage: 4096}, readings[0])
	}
}

// With the leaf hidden and its parent readable, the parent's limit and usage are in the result.
func TestReadParentOfHiddenLeaf(t *testing.T) {
	t.Parallel()

	tr := cgrouptest.New(t, v2Path, v2Mount).On("/cg", 36).On("/cg/a/b", 99)
	tr.File("/cg/cgroup.controllers", "memory\n").V2Level("/cg/a", "536870912", "8192", v2Stat).V2Level("/cg/a/b", "1", "1", v2Stat)

	require.Equal(t, []Reading{{Path: "/a", Limited: true, Limit: 536870912, Usage: 8192}}, mustRead(t, tr))
}

// A file that changed after the levels were resolved fails the read; it is never read as 0 or as "no limit".
func TestReadErrors(t *testing.T) {
	t.Parallel()

	const tooLarge = "1152921504606846977"

	tests := []struct {
		name    string
		version int
		file    string
		text    string
	}{
		{"memory.max is not a number", 2, "memory.max", "lots\n"},
		{"memory.max above 2^60", 2, "memory.max", tooLarge + "\n"},
		{"memory.current is the word max", 2, "memory.current", "max\n"},
		{"memory.current above 2^60", 2, "memory.current", tooLarge + "\n"},
		{"memory.stat without inactive_file", 2, "memory.stat", "anon 4096\n"},
		{"inactive_file above 2^60", 2, "memory.stat", "inactive_file " + tooLarge + "\n"},
		{"memory.limit_in_bytes is the word max", 1, "memory.limit_in_bytes", "max\n"},
		{"memory.limit_in_bytes between 2^60 and no limit", 1, "memory.limit_in_bytes", tooLarge + "\n"},
		{"memory.usage_in_bytes above 2^60", 1, "memory.usage_in_bytes", tooLarge + "\n"},
		{"memory.stat without total_inactive_file", 1, "memory.stat", "hierarchical_memory_limit 268435456\n"},
		{"memory.stat without hierarchical_memory_limit", 1, "memory.stat", "total_inactive_file 0\n"},
		{"hierarchical_memory_limit between 2^60 and no limit", 1, "memory.stat", "total_inactive_file 0\nhierarchical_memory_limit " + tooLarge + "\n"},
		{"total_inactive_file above 2^60", 1, "memory.stat", "total_inactive_file " + tooLarge + "\nhierarchical_memory_limit 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
			if tt.version == 1 {
				tr = v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
			}
			res := mustResolve(t, tr)
			_, err := res.Read()
			require.NoError(t, err)

			tr.File("/cg/a/"+tt.file, tt.text)
			_, err = res.Read()
			require.Error(t, err)
			require.Contains(t, err.Error(), "level /a:")
		})
	}
}

// A level is read through the files whose mount the resolution checked, which stay open:
// another file put under the name of one, as a mount placed over it would, is not read.
func TestReadKeepsTheCheckedFiles(t *testing.T) {
	t.Parallel()

	tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
	res := mustResolve(t, tr)
	want, err := res.Read()
	require.NoError(t, err)

	for _, file := range []string{"memory.max", "memory.current", "memory.stat"} {
		rm(t, tr, "/cg/a/b/"+file)
		tr.File("/cg/a/b/"+file, "another file\n")
	}
	got, err := res.Read()
	require.NoError(t, err)
	require.Equal(t, want, got)
}

// A file longer than one read takes is read on from where the read before it ended.
func TestReadFileLongerThanOneRead(t *testing.T) {
	t.Parallel()

	tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
	res := mustResolve(t, tr)
	tr.File("/cg/a/b/memory.stat", strings.Repeat("anon 4096\n", 1000)+"inactive_file 12288\n")

	for range 2 {
		got, err := res.Read()
		require.NoError(t, err)
		require.Equal(t, uint64(12288), got[0].InactiveFile)
	}
}

// Every read of a kept file begins at its start, also the one after a read that failed part of the way.
func TestReadStartsEachFileAtItsStart(t *testing.T) {
	t.Parallel()

	tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
	res := mustResolve(t, tr)
	want, err := res.Read()
	require.NoError(t, err)

	// Longer than a file of one number may be: the read stops past the bound, part of the way through.
	tr.File("/cg/a/b/memory.current", strings.Repeat("1", 4096)+"\n")
	_, err = res.Read()
	require.Error(t, err)

	tr.File("/cg/a/b/memory.current", "8192\n")
	got, err := res.Read()
	require.NoError(t, err)
	want[0].Usage = 8192
	require.Equal(t, want, got)
}

// The values at the edge of what a reading may be: 2^60 is used, and so is the number just below it.
func TestReadLargestValues(t *testing.T) {
	t.Parallel()

	for _, v := range []string{"1152921504606846975", "1152921504606846976"} {
		tr := cgrouptest.New(t, "0::/\n", v2Mount).On("/cg", 36)
		tr.V2Level("/cg", v, v, "inactive_file "+v+"\n")

		readings := mustRead(t, tr)
		require.Len(t, readings, 1)
		require.Equal(t, v, strconv.FormatUint(readings[0].Limit, 10))
		require.Equal(t, readings[0].Limit, readings[0].Usage)
		require.Equal(t, readings[0].Limit, readings[0].InactiveFile)
	}
}

// cgroup v1 without hierarchical accounting is refused, whichever visible level has it switched off.
func TestReadRefusesNoHierarchy(t *testing.T) {
	t.Parallel()

	for _, dir := range []string{"/cg/a/b", "/cg/a", "/cg"} {
		tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
		tr.File(dir+"/memory.use_hierarchy", "0\n")

		_, err := mustResolve(t, tr).Read()
		require.ErrorIs(t, err, ErrNoHierarchy, dir)
	}

	// A value that is neither 0 nor 1 is an error of its own, not a refusal and not a pass.
	tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
	tr.File("/cg/a/memory.use_hierarchy", "2\n")
	_, err := mustResolve(t, tr).Read()
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNoHierarchy)
}

// The setting is read through the mount that shows the level intact: a covering file that says 0 is not read.
func TestReadSkipsCoveredUseHierarchy(t *testing.T) {
	t.Parallel()

	tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount+v1Second), "/cg", "/cg2").On("/cg", 49).On("/cg2", 51)
	tr.File("/cg/a/b/memory.use_hierarchy", "0\n").On("/cg/a/b/memory.use_hierarchy", 99)

	require.Len(t, mustRead(t, tr), 3)
}

// On cgroup v1 the process's own level must still hold the process: a cgroup renamed away keeps what was kept.
func TestReadNotMember(t *testing.T) {
	t.Parallel()

	for _, text := range []string{"1\n", ""} {
		tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
		res := mustResolve(t, tr)
		tr.File("/cg/a/b/tasks", text)

		_, err := res.Read()
		require.ErrorIs(t, err, ErrNotMember, "%q", text)
	}

	tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
	res := mustResolve(t, tr)
	tr.File("/cg/a/b/tasks", "x\n")
	_, err := res.Read()
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNotMember)

	rm(t, tr, "/cg/a/b/tasks")
	_, err = res.Read()
	require.Error(t, err)

	// The levels above the process's own are not asked, and neither is the root nor a level of cgroup v2.
	tr = v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
	res = mustResolve(t, tr)
	tr.File("/cg/a/tasks", "1\n")
	_, err = res.Read()
	require.NoError(t, err)

	tr = cgrouptest.New(t, "4:memory:/\n", v1Mount).On("/cg", 49)
	tr.V1Level("/cg", "536870912", "104857600", "total_inactive_file 0\nhierarchical_memory_limit 536870912\n")
	rm(t, tr, "/cg/tasks")
	require.Len(t, mustRead(t, tr), 1)
}
