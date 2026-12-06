package cgroup

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup/cgrouptest"
)

// The layout most constructed fixtures start from: cgroup v2, the process in /a/b, the whole hierarchy mounted at /cg.
// The mounts of these fixtures are written by hand; no test can place a real one.
const (
	v2Path  = "0::/a/b\n"
	v2Mount = "36 35 0:30 / /cg rw,nosuid,nodev,noexec,relatime shared:9 - cgroup2 cgroup2 rw\n"
	// A second mount of the same hierarchy.
	v2Second = "38 35 0:30 / /cg2 rw,nosuid,nodev,noexec,relatime - cgroup2 cgroup2 rw\n"
	otherFS  = "35 25 0:29 / /sys ro,nosuid,nodev,noexec shared:7 - tmpfs tmpfs ro,mode=755\n"

	v1Path   = "11:memory:/a/b\n0::/a/b\n"
	v1Mount  = "49 35 0:43 / /cg rw,nosuid,nodev,noexec,relatime shared:24 - cgroup cgroup rw,memory\n"
	v1Second = "51 35 0:43 / /cg2 rw,nosuid,nodev,noexec,relatime - cgroup cgroup rw,memory\n"

	v1Stat = "total_inactive_file 0\nhierarchical_memory_limit 268435456\n"
	v2Stat = "inactive_file 0\n"
)

func text(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)

	return string(data)
}

// v2Tree puts the three levels of /a/b under each of the given mount points, the real root at the top.
func v2Tree(tr *cgrouptest.Tree, points ...string) *cgrouptest.Tree {
	for _, p := range points {
		tr.File(p+"/cgroup.controllers", "cpuset cpu io memory hugetlb pids rdma misc\n").File(p+"/memory.stat", v2Stat)
		tr.V2Level(p+"/a", "max", "8192", v2Stat).V2Level(p+"/a/b", "268435456", "4096", v2Stat)
	}

	return tr
}

func v1Tree(tr *cgrouptest.Tree, points ...string) *cgrouptest.Tree {
	for _, p := range points {
		tr.V1Level(p, "9223372036854771712", "16384", v1Stat)
		tr.V1Level(p+"/a", "9223372036854771712", "8192", v1Stat).V1Level(p+"/a/b", "268435456", "4096", v1Stat)
	}

	return tr
}

func mustResolve(t *testing.T, tr *cgrouptest.Tree) *Resolution {
	t.Helper()

	res, err := Resolve(tr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Close() })

	return res
}

// shape lists the visible levels as "path through mount", with a note for a level without memory files.
func shape(res *Resolution) []string {
	if len(res.Levels) == 0 {
		return nil
	}
	out := make([]string, 0, len(res.Levels))
	for _, lv := range res.Levels {
		s := lv.Path + " through " + lv.Mount.Point[strings.LastIndex(lv.Mount.Point, "/"):]
		if !lv.Memory {
			s += ", no memory files"
		}
		out = append(out, s)
	}

	return out
}

// The layouts that were measured, with the text of the two files as the guests recorded it.
func TestResolveMeasuredLayouts(t *testing.T) {
	t.Parallel()

	t.Run("cgroup v1 container, Linux 5.4", func(t *testing.T) {
		t.Parallel()

		// The root field of the mount is the path of the process, so the mount point is the own level.
		tr := cgrouptest.New(t, text(t, "linux-5.4/cgroup.docker"), text(t, "linux-5.4/mountinfo.docker"))
		tr.V1Level("/sys/fs/cgroup/memory", "268435456", "3125248", text(t, "linux-5.4/memory.stat")).On("/sys/fs/cgroup/memory", 3001)

		res := mustResolve(t, tr)
		require.Equal(t, 1, res.Version)
		require.Len(t, res.Levels, 1)
		require.Equal(t, res.Path, res.Levels[0].Path)
		require.True(t, res.Levels[0].Memory)
		require.Equal(t, 3001, res.Levels[0].Mount.ID)
	})

	t.Run("hybrid node, Linux 5.4", func(t *testing.T) {
		t.Parallel()

		const point = "/sys/fs/cgroup/memory"
		tr := cgrouptest.New(t, text(t, "linux-5.4/cgroup.node"), text(t, "linux-5.4/mountinfo.node")).On(point, 49)
		for _, dir := range []string{"", "/user.slice", "/user.slice/user-1000.slice", "/user.slice/user-1000.slice/session-26.scope"} {
			tr.V1Level(point+dir, "9223372036854771712", "4096", v1Stat)
		}

		require.Equal(t, []string{
			"/user.slice/user-1000.slice/session-26.scope through /memory",
			"/user.slice/user-1000.slice through /memory",
			"/user.slice through /memory",
			"/ through /memory",
		}, shape(mustResolve(t, tr)))
	})

	t.Run("cgroup v2 container in its own namespace, Linux 6.8", func(t *testing.T) {
		t.Parallel()

		// The root of a cgroup namespace sits at the mount point and has the memory files.
		tr := cgrouptest.New(t, text(t, "linux-6.8/cgroup.docker"), text(t, "linux-6.8/mountinfo.docker"))
		tr.V2Level("/sys/fs/cgroup", "268435456", "2043904", text(t, "linux-6.8/memory.stat")).On("/sys/fs/cgroup", 1691)

		res := mustResolve(t, tr)
		require.Equal(t, 2, res.Version)
		require.Equal(t, []string{"/ through /cgroup"}, shape(res))
	})

	t.Run("cgroup v2 node, Linux 6.8", func(t *testing.T) {
		t.Parallel()

		// The real root has cgroup.controllers and neither memory.max nor memory.current.
		const point = "/sys/fs/cgroup"
		tr := cgrouptest.New(t, text(t, "linux-6.8/cgroup.node"), text(t, "linux-6.8/mountinfo.node")).On(point, 33)
		tr.File(point+"/cgroup.controllers", text(t, "linux-6.8/cgroup.controllers"))
		for _, dir := range []string{"/user.slice", "/user.slice/user-1000.slice", "/user.slice/user-1000.slice/session-23.scope"} {
			tr.V2Level(point+dir, "max", "4096", v2Stat)
		}

		require.Equal(t, []string{
			"/user.slice/user-1000.slice/session-23.scope through /cgroup",
			"/user.slice/user-1000.slice through /cgroup",
			"/user.slice through /cgroup",
			"/ through /cgroup, no memory files",
		}, shape(mustResolve(t, tr)))
	})

	t.Run("hybrid node without its cgroup v1 memory mount", func(t *testing.T) {
		t.Parallel()

		// The recorded mountinfo with the line of the memory controller taken out.
		// The cgroup v2 mount beside it has every file, and is not tried.
		var lines []string
		for line := range strings.Lines(text(t, "linux-5.4/mountinfo.node")) {
			if !strings.HasSuffix(line, "rw,memory\n") {
				lines = append(lines, line)
			}
		}
		tr := cgrouptest.New(t, text(t, "linux-5.4/cgroup.node"), strings.Join(lines, "")).On("/sys/fs/cgroup/unified", 36)
		tr.V2Level("/sys/fs/cgroup/unified/user.slice/user-1000.slice/session-26.scope", "268435456", "4096", v2Stat)

		res := mustResolve(t, tr)
		require.Equal(t, 1, res.Version)
		require.Empty(t, res.Levels)
	})
}

// What the two files of /proc decide before anything is opened.
func TestResolveCandidates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		cgroup    string
		mountinfo string
		want      []string
	}{
		{"neither line in /proc/self/cgroup", "1:name=systemd:/a/b\n", v2Mount, nil},
		{"no cgroup mount at all", v2Path, otherFS, nil},
		{"a cgroup v1 mount for a cgroup v2 process", v2Path, v1Mount, nil},
		{"a cgroup v1 mount without the memory controller", v1Path, strings.Replace(v1Mount, "rw,memory", "rw,memory_x", 1), nil},
		{
			"memory among the controllers of one mount", "6:memory,hugetlb:/a/b\n",
			strings.Replace(v1Mount, "rw,memory", "rw,hugetlb,memory", 1),
			[]string{"/a/b through /cg", "/a through /cg", "/ through /cg"},
		},
		{"a root field that is not a prefix of the path", v1Path, strings.Replace(v1Mount, " / /cg", " /x /cg", 1), nil},
		{"a root field that is a prefix by letters only", v1Path, strings.Replace(v1Mount, " / /cg", " /a/bb /cg", 1), nil},
		{
			"a root field in the middle of the path", v1Path, strings.Replace(v1Mount, " / /cg", " /a /cg/a", 1),
			[]string{"/a/b through /a", "/a through /a"},
		},
		// A container that also mounts the hierarchy of its host gets this root field.
		{"a root field of /.. as the only mount", v1Path, strings.Replace(v1Mount, " / /cg", " /.. /cg", 1), nil},
		{
			"a root field of /.. beside a normal mount", v1Path, strings.Replace(v1Mount, " / /cg", " /.. /cg2", 1) + v1Mount,
			[]string{"/a/b through /cg", "/a through /cg", "/ through /cg"},
		},
		{"a mount point with a .. component", v1Path, strings.Replace(v1Mount, " / /cg", " / /cg2/../cg", 1), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tr := cgrouptest.New(t, tt.cgroup, tt.mountinfo).On("/cg", 49).On("/cg2", 49)
			v1Tree(tr, "/cg", "/cg2")

			require.Equal(t, tt.want, shape(mustResolve(t, tr)))
		})
	}
}

func TestResolveEscapedSpace(t *testing.T) {
	t.Parallel()

	// mountinfo escapes a space in the root field and the mount point; /proc/self/cgroup writes it as it is.
	tr := cgrouptest.New(t, "0::/a b/c\n", `36 35 0:30 /a\040b /c\040g rw - cgroup2 cgroup2 rw`+"\n").On("/c g", 36)
	tr.V2Level("/c g", "max", "8192", v2Stat).V2Level("/c g/c", "max", "4096", v2Stat)

	require.Equal(t, []string{"/a b/c through /c g", "/a b through /c g"}, shape(mustResolve(t, tr)))
}

// A path the kernel writes for a process outside the root of its cgroup namespace is refused, and nothing is opened.
func TestResolveRefusesPath(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/../a", "/a/./b", "/a//b", "a/b", ""} {
		tr := v2Tree(cgrouptest.New(t, "0::"+path+"\n", v2Mount), "/cg")

		_, err := Resolve(tr)
		require.Error(t, err, "%q", path)
	}
}

// A directory that is not on its candidate's mount is not shown through that candidate, and neither is anything below it.
func TestResolveHiddenDirectories(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		mountinfo string
		arrange   func(tr *cgrouptest.Tree)
		want      []string
	}{
		{"nothing hidden", v2Mount, func(*cgrouptest.Tree) {}, []string{"/a/b through /cg", "/a through /cg", "/ through /cg, no memory files"}},
		// A tmpfs, another cgroup mount and a mount moved over the candidate all look the same from here:
		// the directory at the mount point is on a mount with another ID.
		{"the mount point covered", v2Mount, func(tr *cgrouptest.Tree) { tr.On("/cg", 99) }, nil},
		{
			"the mount point covered, a second mount intact", v2Mount + v2Second, func(tr *cgrouptest.Tree) { tr.On("/cg", 99) },
			[]string{"/a/b through /cg2", "/a through /cg2", "/ through /cg2, no memory files"},
		},
		{
			"a mount on the way to the directory", v2Mount, func(tr *cgrouptest.Tree) { tr.On("/cg/a", 99) },
			[]string{"/ through /cg, no memory files"},
		},
		{
			"a mount on the directory itself", v2Mount, func(tr *cgrouptest.Tree) { tr.On("/cg/a/b", 99) },
			[]string{"/a through /cg", "/ through /cg, no memory files"},
		},
		{
			"the leaf hidden through one mount and shown by the other", v2Mount + v2Second, func(tr *cgrouptest.Tree) { tr.On("/cg/a/b", 99) },
			[]string{"/a/b through /cg2", "/a through /cg", "/ through /cg, no memory files"},
		},
		// The directory the link leads to is on the candidate's mount, so only the refusal to follow it keeps it out.
		{
			"a symbolic link back onto the candidate", v2Mount, func(tr *cgrouptest.Tree) {
				require.NoError(t, os.Rename(tr.Path("/cg/a"), tr.Path("/cg/real")))
				tr.Link("/cg/a", "/cg/real")
			},
			[]string{"/ through /cg, no memory files"},
		},
		// The plan's case: a cover over the mount point holds a link to a directory on the candidate's mount.
		{
			"the mount point a symbolic link onto the candidate", v2Mount, func(tr *cgrouptest.Tree) {
				require.NoError(t, os.Rename(tr.Path("/cg"), tr.Path("/real")))
				tr.Link("/cg", "/real").On("/real", 36)
			},
			nil,
		},
		{
			"a file where a directory should be", v2Mount, func(tr *cgrouptest.Tree) {
				require.NoError(t, os.RemoveAll(tr.Path("/cg/a")))
				tr.File("/cg/a", "")
			},
			[]string{"/ through /cg, no memory files"},
		},
		{
			"the cgroup of the process removed", v2Mount, func(tr *cgrouptest.Tree) { require.NoError(t, os.RemoveAll(tr.Path("/cg/a/b"))) },
			[]string{"/a through /cg", "/ through /cg, no memory files"},
		},
		{"no directory at the mount point", v2Mount, func(tr *cgrouptest.Tree) { require.NoError(t, os.RemoveAll(tr.Path("/cg"))) }, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tr := v2Tree(cgrouptest.New(t, v2Path, tt.mountinfo), "/cg", "/cg2").On("/cg", 36).On("/cg2", 38)
			tt.arrange(tr)

			require.Equal(t, tt.want, shape(mustResolve(t, tr)))
		})
	}
}

// Two mounts that each show a part of the path: one the cgroup of the process, the other its parent.
func TestResolveTwoPartialCandidates(t *testing.T) {
	t.Parallel()

	leaf := "40 35 0:43 /a/b /leaf rw - cgroup cgroup rw,memory\n"
	parent := "41 35 0:43 /a /par rw - cgroup cgroup rw,memory\n"

	for _, mountinfo := range []string{leaf + parent, parent + leaf} {
		tr := cgrouptest.New(t, v1Path, mountinfo).On("/leaf", 40).On("/par", 41).On("/par/b", 99)
		tr.V1Level("/leaf", "268435456", "4096", v1Stat).V1Level("/par", "536870912", "8192", v1Stat).V1Level("/par/b", "1", "1", v1Stat)

		require.Equal(t, []string{"/a/b through /leaf", "/a through /par"}, shape(mustResolve(t, tr)))
	}
}

// A bind mount can cover one file of a level.
// The covering file holds what would change the answer, so it must not be read:
// the level comes from a mount that shows every file, in either order of the two, or the resolution fails.
func TestResolveCoveredFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		version int
		file    string
		cover   string
	}{
		{2, "cgroup.controllers", "cpu io\n"},
		{2, "memory.max", "max\n"},
		{2, "memory.current", "0\n"},
		{2, "memory.stat", "inactive_file 999999999\n"},
		{1, "memory.limit_in_bytes", "9223372036854771712\n"},
		{1, "memory.usage_in_bytes", "0\n"},
		{1, "memory.stat", "total_inactive_file 999999999\nhierarchical_memory_limit 9223372036854771712\n"},
		{1, "memory.use_hierarchy", "0\n"},
		{1, "tasks", "1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()

			build := func(mountinfo ...string) *cgrouptest.Tree {
				tr := cgrouptest.New(t, v2Path, strings.Join(mountinfo, "")).On("/cg", 36).On("/cg2", 38)
				v2Tree(tr, "/cg", "/cg2")
				if tt.version == 1 {
					tr = cgrouptest.New(t, v1Path, strings.Join(mountinfo, "")).On("/cg", 49).On("/cg2", 51)
					v1Tree(tr, "/cg", "/cg2")
				}

				return tr.File("/cg/a/b/"+tt.file, tt.cover).On("/cg/a/b/"+tt.file, 99)
			}
			first, second := v2Mount, v2Second
			if tt.version == 1 {
				first, second = v1Mount, v1Second
			}

			res := mustResolve(t, build(first, second))
			require.Equal(t, "/a/b through /cg2", shape(res)[0])
			require.Equal(t, "/a through /cg", shape(res)[1])

			res = mustResolve(t, build(second, first))
			require.Equal(t, "/a/b through /cg2", shape(res)[0])

			// Covered through the only mount, and through both: an error, not a result without the level.
			_, err := Resolve(build(first))
			require.Error(t, err)

			both := build(first, second)
			both.File("/cg2/a/b/"+tt.file, tt.cover).On("/cg2/a/b/"+tt.file, 98)
			_, err = Resolve(both)
			require.Error(t, err)
		})
	}
}

// A mount placed after the directory was checked and before its files are opened is found by the check of the file.
func TestResolveMountDuringResolution(t *testing.T) {
	t.Parallel()

	tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
	tr.After("/cg/a/b", func() { tr.On("/cg/a/b/memory.max", 99) })

	_, err := Resolve(tr)
	require.Error(t, err)
}

// The entry of a candidate is read again after the walk.
// When it is gone or differs in any field, the resolution fails, even with a second candidate that is intact:
// what the ID named in the first read is no longer known.
func TestResolveMountinfoChanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		first  string
		second string
	}{
		{"the entry is gone", v1Mount, otherFS},
		{"the ID names a mount with another root field", v1Mount, strings.Replace(v1Mount, " / /cg", " /a /cg", 1)},
		{"the ID names a mount at another mount point", v1Mount, strings.Replace(v1Mount, " / /cg", " / /cg2", 1)},
		{"only the type of the file system differs", v1Mount, strings.Replace(v1Mount, "- cgroup cgroup", "- cgroup2 cgroup", 1)},
		{"only the controllers differ", v1Mount, strings.Replace(v1Mount, "rw,memory", "rw,memory,hugetlb", 1)},
		{"a second candidate is intact", v1Mount + v1Second, v1Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tr := v1Tree(cgrouptest.New(t, v1Path, tt.first, tt.second), "/cg", "/cg2").On("/cg", 49).On("/cg2", 51)

			_, err := Resolve(tr)
			require.Error(t, err)
		})
	}
}

// The options of cgroup v2 belong to its one superblock, which a mount of cgroup2 elsewhere on the machine sets:
// a change of them alone during the walk is no move, while any other change still fails the resolution.
func TestResolveCgroupV2OptionsChanged(t *testing.T) {
	t.Parallel()

	reset := strings.Replace(v2Mount, "cgroup2 cgroup2 rw\n", "cgroup2 cgroup2 rw,nsdelegate,memory_recursiveprot\n", 1)
	tr := v2Tree(cgrouptest.New(t, v2Path, reset, v2Mount), "/cg").On("/cg", 36)
	require.Len(t, mustResolve(t, tr).Levels, 3)

	moved := strings.Replace(reset, " / /cg", " / /cg2", 1)
	tr = v2Tree(cgrouptest.New(t, v2Path, v2Mount, moved), "/cg").On("/cg", 36)
	_, err := Resolve(tr)
	require.Error(t, err)
}

// Which files a cgroup v2 level needs, and the two absences that are expected.
func TestResolveLevelFilesV2(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(tr *cgrouptest.Tree)
		want    []string
		fails   bool
	}{
		{
			"a level without the memory controller", func(tr *cgrouptest.Tree) {
				require.NoError(t, os.RemoveAll(tr.Path("/cg/a/b")))
				tr.File("/cg/a/b/cgroup.controllers", "cpu io\n")
			},
			[]string{"/a/b through /cg, no memory files", "/a through /cg", "/ through /cg, no memory files"}, false,
		},
		{
			"a level with no controller at all", func(tr *cgrouptest.Tree) {
				require.NoError(t, os.RemoveAll(tr.Path("/cg/a/b")))
				tr.File("/cg/a/b/cgroup.controllers", "")
			},
			[]string{"/a/b through /cg, no memory files", "/a through /cg", "/ through /cg, no memory files"}, false,
		},
		{"a level without cgroup.controllers", func(tr *cgrouptest.Tree) { rm(t, tr, "/cg/a/b/cgroup.controllers") }, nil, true},
		{"a level without memory.max", func(tr *cgrouptest.Tree) { rm(t, tr, "/cg/a/b/memory.max") }, nil, true},
		{"a level without memory.current", func(tr *cgrouptest.Tree) { rm(t, tr, "/cg/a/b/memory.current") }, nil, true},
		{"a level without memory.stat", func(tr *cgrouptest.Tree) { rm(t, tr, "/cg/a/b/memory.stat") }, nil, true},
		{
			"a level below the root without memory.max and memory.current", func(tr *cgrouptest.Tree) {
				rm(t, tr, "/cg/a/memory.max")
				rm(t, tr, "/cg/a/memory.current")
			}, nil, true,
		},
		{"the mount point without cgroup.controllers", func(tr *cgrouptest.Tree) { rm(t, tr, "/cg/cgroup.controllers") }, nil, true},
		{"the mount point with memory.max only", func(tr *cgrouptest.Tree) { tr.File("/cg/memory.max", "max\n") }, nil, true},
		{
			"the mount point with the memory files: the root of a namespace", func(tr *cgrouptest.Tree) {
				tr.File("/cg/memory.max", "max\n").File("/cg/memory.current", "4096\n")
			},
			[]string{"/a/b through /cg", "/a through /cg", "/ through /cg"}, false,
		},
		{"cgroup.controllers with two lines", func(tr *cgrouptest.Tree) { tr.File("/cg/a/cgroup.controllers", "cpu\nmemory\n") }, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
			tt.arrange(tr)

			if tt.fails {
				_, err := Resolve(tr)
				require.Error(t, err)

				return
			}
			require.Equal(t, tt.want, shape(mustResolve(t, tr)))
		})
	}
}

// On cgroup v1 every file of every visible level has to be there, the root included.
func TestResolveLevelFilesV1(t *testing.T) {
	t.Parallel()

	for _, dir := range []string{"/cg", "/cg/a", "/cg/a/b"} {
		for _, file := range []string{"memory.limit_in_bytes", "memory.usage_in_bytes", "memory.stat", "memory.use_hierarchy"} {
			tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
			rm(t, tr, dir+"/"+file)

			_, err := Resolve(tr)
			require.Error(t, err, "%s/%s", dir, file)
		}
	}

	// tasks is read for the process's own level only.
	for _, dir := range []string{"/cg", "/cg/a"} {
		tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
		rm(t, tr, dir+"/tasks")
		mustResolve(t, tr)
	}
	tr := v1Tree(cgrouptest.New(t, v1Path, v1Mount), "/cg").On("/cg", 49)
	rm(t, tr, "/cg/a/b/tasks")
	_, err := Resolve(tr)
	require.Error(t, err)
}

// A mount ID that cannot be read fails the resolution.
// It is never taken to mean that a level is not visible, which would leave the terms of the host alone.
func TestResolveMountIDUnreadable(t *testing.T) {
	t.Parallel()

	for _, p := range []string{"/cg", "/cg/a", "/cg/a/b", "/cg/a/b/memory.max", "/cg/cgroup.controllers"} {
		tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount+v2Second), "/cg", "/cg2").On("/cg", 36).On("/cg2", 38).NoMountID(p)

		_, err := Resolve(tr)
		require.Error(t, err, p)
	}
}

// An open that fails for a reason no mount explains fails the resolution too.
func TestResolveDirectoryUnreadable(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root opens a directory whatever its mode")
	}
	tr := v2Tree(cgrouptest.New(t, v2Path, v2Mount), "/cg").On("/cg", 36)
	require.NoError(t, os.Chmod(tr.Path("/cg/a"), 0))
	t.Cleanup(func() { _ = os.Chmod(tr.Path("/cg/a"), 0o700) })

	_, err := Resolve(tr)
	require.ErrorIs(t, err, syscall.EACCES)
}

func TestResolveUnreadableProcFiles(t *testing.T) {
	t.Parallel()

	_, err := Resolve(cgrouptest.New(t, "0::/a\n"))
	require.Error(t, err, "no mountinfo")

	_, err = Resolve(cgrouptest.New(t, "0::/a\n", "not a line of mountinfo\n"))
	require.Error(t, err)

	_, err = Resolve(cgrouptest.New(t, "0::/a\n", v2Mount, "not a line of mountinfo\n"))
	require.Error(t, err, "the second read")

	_, err = Resolve(cgrouptest.New(t, "not a line\n", v2Mount))
	require.Error(t, err)
}

// A resolution that succeeds keeps the directory of each visible level and the files the level is read through,
// and nothing else: not tasks, and no file of a candidate that did not supply the level.
// One that fails keeps nothing, wherever it failed.
// It is not parallel: it counts the descriptors of the whole process.
func TestResolveClosesDescriptors(t *testing.T) { //nolint:paralleltest,tparallel // counts the descriptors of the process
	count := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		require.NoError(t, err)

		return len(entries)
	}
	before := count()

	failing := v2Tree(cgrouptest.New(t, v2Path, v2Mount+v2Second), "/cg", "/cg2").On("/cg", 36).On("/cg2", 38)
	rm(t, failing, "/cg/a/memory.stat")
	_, err := Resolve(failing)
	require.Error(t, err)
	require.Equal(t, before, count())

	changed := v1Tree(cgrouptest.New(t, v1Path, v1Mount, otherFS), "/cg").On("/cg", 49)
	_, err = Resolve(changed)
	require.Error(t, err)
	require.Equal(t, before, count())

	res, err := Resolve(v2Tree(cgrouptest.New(t, v2Path, v2Mount+v2Second), "/cg", "/cg2").On("/cg", 36).On("/cg2", 38))
	require.NoError(t, err)
	// The directory of each of the three levels, and the three files of each of the two that have memory files.
	require.Equal(t, before+9, count())
	require.NoError(t, res.Close())
	require.Equal(t, before, count())

	two := func(version int) *cgrouptest.Tree {
		if version == 1 {
			return v1Tree(cgrouptest.New(t, v1Path, v1Mount+v1Second), "/cg", "/cg2").On("/cg", 49).On("/cg2", 51)
		}

		return v2Tree(cgrouptest.New(t, v2Path, v2Mount+v2Second), "/cg", "/cg2").On("/cg", 36).On("/cg2", 38)
	}
	// The last file a level is checked through, which is found after the others were opened.
	last := map[int]string{1: "/cg/a/b/tasks", 2: "/cg/a/b/memory.stat"}
	// The directories of three levels; on cgroup v1 four files of each, on cgroup v2 three of each of two.
	open := map[int]int{1: 3 + 3*4, 2: 3 + 2*3}
	for _, version := range []int{1, 2} {
		// The first candidate is passed over for the process's own level, and the files it had opened are closed.
		res, err := Resolve(two(version).On(last[version], 99))
		require.NoError(t, err)
		require.Equal(t, "/a/b through /cg2", shape(res)[0])
		require.Equal(t, before+open[version], count(), version)
		require.NoError(t, res.Close())
		require.Equal(t, before, count(), version)

		// The check fails part of the way through the files of a level.
		_, err = Resolve(two(version).NoMountID(last[version]))
		require.Error(t, err)
		require.Equal(t, before, count(), version)
	}
}

// The Source of the running process reads the mount ID the kernel reports.
// A directory and a file in it are on one mount on any host, whatever its number.
func TestProcMountID(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(dir+"/file", nil, 0o600))
	d, err := openAt(atCWD, dir, dirFlags)
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	f, err := openAt(int(d.Fd()), "file", fileFlags)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })

	dirID, err := Proc.MountID(d)
	require.NoError(t, err)
	fileID, err := Proc.MountID(f)
	require.NoError(t, err)
	require.Equal(t, dirID, fileID)
	require.Positive(t, dirID)
}

func rm(t *testing.T, tr *cgrouptest.Tree, p string) {
	t.Helper()
	require.NoError(t, os.Remove(tr.Path(p)))
}

func TestOpenFileReadsToTheEnd(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "value")
	require.NoError(t, os.WriteFile(path, []byte("4096\n"), 0o600))

	f, err := OpenFile(path)
	require.NoError(t, err)
	n, err := ParseNumber(f)
	require.NoError(t, err)
	require.Equal(t, uint64(4096), n)
	require.NoError(t, f.Close())

	// A read that fails is an error, and is not taken for the end of the file.
	f, err = OpenFile(t.TempDir())
	require.NoError(t, err)
	_, err = ParseNumber(f)
	require.ErrorIs(t, err, syscall.EISDIR)
	require.NoError(t, f.Close())

	f, err = OpenFile(filepath.Join(t.TempDir(), "absent"))
	require.ErrorIs(t, err, syscall.ENOENT)
	require.Nil(t, f)
}
