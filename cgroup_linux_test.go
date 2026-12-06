package oomori

import (
	"io"
	"math"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup"
	"github.com/arloliu/oomori/internal/cgroup/cgrouptest"
)

// countingSource counts the mount IDs asked for, and can fail the read of /proc/self/cgroup.
type countingSource struct {
	*cgrouptest.Tree
	mountIDs atomic.Int64
	procErr  atomic.Bool
}

func (c *countingSource) MountID(f *os.File) (int, error) {
	c.mountIDs.Add(1)

	return c.Tree.MountID(f)
}

func (c *countingSource) ProcCgroup() (io.ReadCloser, error) {
	if c.procErr.Load() {
		return nil, errRead
	}

	return c.Tree.ProcCgroup()
}

// treeGuard is a guard on a fixture tree, with a host of 8 GiB and GOMEMLIMIT unset.
type treeGuard struct {
	*Guard
	src   *countingSource
	clock *fakeClock
	host  *fakeReads
}

func newTreeGuard(t *testing.T, tr *cgrouptest.Tree) *treeGuard {
	t.Helper()
	tg := &treeGuard{
		src:   &countingSource{Tree: tr},
		clock: &fakeClock{t: time.Unix(1000, 0)},
		host:  &fakeReads{total: 8 * gib, available: 8 * gib, rt: goRuntime{limit: math.MaxInt64}},
	}
	s := seams{
		levels:  cgroup.NewLevels(tg.src),
		host:    tg.host.host,
		runtime: tg.host.runtime,
		clock:   tg.clock,
	}
	g, err := newGuard(s, "", []Option{WithSafetyMargin(0), WithInterval(100 * time.Millisecond)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })
	tg.Guard = g

	return tg
}

// resolutions returns how many times the levels were resolved: each resolution reads mountinfo twice.
func (tg *treeGuard) resolutions() int {
	return tg.src.MountinfoReads() / 2
}

// The process in /a/b; /a is limited to 1 GiB with 600 MiB used, /a/b to 2 GiB with 100 MiB used.
func newV2Tree(t *testing.T) *cgrouptest.Tree {
	t.Helper()

	return v2Levels(t, "1073741824", "629145600", "2147483648", "104857600")
}

func TestLevelsUnchangedPathResolvesNothing(t *testing.T) {
	t.Parallel()
	tg := newTreeGuard(t, newV2Tree(t))
	require.Equal(t, 1, tg.resolutions())
	ids := tg.src.mountIDs.Load()

	require.NoError(t, tg.sample())
	assert.Equal(t, 1, tg.resolutions(), "no mountinfo read")
	assert.Equal(t, ids, tg.src.mountIDs.Load(), "no mount ID read")
	assert.Equal(t, int64(1024-600)*mib, tg.Available())
	assert.Equal(t, "/a", tg.Stats().Tightest)
}

// unreadable is what a test writes into a kept file to fail the read of it.
// Removing the file would not: the fixture is a tree of regular files, and a kept descriptor of one that was removed
// still reads, where one of a removed cgroup fails.
const unreadable = "not a number\n"

func TestLevelsFileUnreadableDuringASampleResolvesOnce(t *testing.T) {
	t.Parallel()
	tr := newV2Tree(t)
	tg := newTreeGuard(t, tr)

	tr.File("/cg/a/b/memory.current", unreadable)
	// The file reads again by the time the resolution checks it.
	tr.After("/cg", func() { tr.File("/cg/a/b/memory.current", "104857600\n") })
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions(), "one resolution, then every file read anew")

	tr.File("/cg/a/b/memory.current", unreadable)
	require.Error(t, tg.sample())
	assert.Equal(t, 3, tg.resolutions(), "unreadable for good: it fails after that one attempt")
}

func TestLevelsHiddenLevelsFailUntilRestored(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		hide    string
		restore func(tr *cgrouptest.Tree)
	}{
		// The kept files of a removed level fail their read, as those of a removed cgroup do.
		"the leaf": {"/cg/a/b", func(tr *cgrouptest.Tree) {
			tr.V2Level("/cg/a/b", "2147483648", "104857600", "inactive_file 0\n")
		}},
		"every level": {"/cg/a", func(tr *cgrouptest.Tree) {
			tr.V2Level("/cg/a", "1073741824", "629145600", "inactive_file 0\n")
			tr.V2Level("/cg/a/b", "2147483648", "104857600", "inactive_file 0\n")
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr := newV2Tree(t)
			tg := newTreeGuard(t, tr)
			live := reserve(t, tg.Guard, 100*mib)
			released := reserve(t, tg.Guard, 50*mib)
			released.Release()
			available := tg.Available()

			tr.File(tt.hide+"/memory.current", unreadable)
			require.NoError(t, os.RemoveAll(tr.Path(tt.hide)))
			for i := range 2 {
				require.ErrorIs(t, tg.sample(), cgroup.ErrLostLevel)
				assert.Equal(t, available, tg.Available(), "the available amount does not rise")
				assert.Equal(t, 2+i, tg.resolutions(), "every failed sample resolves again")
			}
			tg.clock.advance(2 * time.Second)
			tg.watch()
			require.Equal(t, StateStale, tg.stateNow())

			tt.restore(tr)
			require.NoError(t, tg.sample())
			assert.Equal(t, StateHealthy, tg.stateNow())
			assert.Equal(t, int64(1024-600-100)*mib, tg.Available(), "the live reservation stays held, the release came back")
			live.Release()
		})
	}
}

// The leaf is covered on the first mount and still shown by a second one, so its level moves to the second.
func TestLevelsLevelMovesToAnotherMount(t *testing.T) {
	t.Parallel()
	second := "38 35 0:30 / /cg2 rw,nosuid,nodev,noexec,relatime - cgroup2 cgroup2 rw\n"
	tr := cgrouptest.New(t, v2Path, v2Mount+second).On("/cg", 36).On("/cg2", 38)
	for _, p := range []string{"/cg", "/cg2"} {
		tr.File(p+"/cgroup.controllers", "cpu io memory\n")
		tr.V2Level(p+"/a", "1073741824", "629145600", "inactive_file 0\n")
		tr.V2Level(p+"/a/b", "2147483648", "104857600", "inactive_file 0\n")
	}
	tg := newTreeGuard(t, tr)
	require.Equal(t, int64(1024-600)*mib, tg.Available())

	// A failed read makes the next sample resolve again, and the leaf is then hidden on the first mount.
	tr.On("/cg/a/b", 99)
	tr.File("/cg/a/b/memory.current", unreadable)
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions())
	assert.Len(t, tg.Stats().Cgroups, 2, "every level stays visible")
	assert.Equal(t, int64(1024-600)*mib, tg.Available())
}

// The guard on cgroup v1: the process in /a/b, /a limited to 512 MiB with 400 MiB used.
func TestLevelsCgroupV1(t *testing.T) {
	t.Parallel()
	stat := "total_inactive_file 0\nhierarchical_memory_limit 536870912\n"
	tree := func(t *testing.T) *cgrouptest.Tree {
		t.Helper()
		tr := cgrouptest.New(t, v1Path, v1Mount).On("/cg", 49)
		tr.V1Level("/cg", noLimit, "3221225472", "total_inactive_file 0\nhierarchical_memory_limit "+noLimit+"\n")

		return tr.V1Level("/cg/a", "536870912", "419430400", stat).V1Level("/cg/a/b", noLimit, "104857600", stat)
	}

	tr := tree(t)
	tg := newTreeGuard(t, tr)
	assert.Equal(t, int64(112)*mib, tg.Available())
	assert.Equal(t, "/a", tg.Stats().Tightest)
	assert.Equal(t, uint64(512)*mib, tg.Stats().Total)

	tr.File("/cg/a/memory.usage_in_bytes", "314572800\n")
	require.NoError(t, tg.sample())
	assert.Equal(t, int64(212)*mib, tg.Available(), "the next sample follows the usage")

	t.Run("memory.use_hierarchy of 0 is refused", func(t *testing.T) {
		t.Parallel()
		tr := tree(t).File("/cg/a/memory.use_hierarchy", "0\n")
		_, err := newGuard(seams{
			levels:  cgroup.NewLevels(tr),
			host:    (&fakeReads{total: 8 * gib, available: 8 * gib}).host,
			runtime: (&fakeReads{rt: goRuntime{limit: math.MaxInt64}}).runtime,
			clock:   &fakeClock{t: time.Unix(1000, 0)},
		}, "", nil)
		require.ErrorIs(t, err, cgroup.ErrNoHierarchy)
	})
}

// A cgroup v1 directory renamed away, a new one made under its name and the process moved into it:
// the path is the same, the kept directory names the old cgroup, and its tasks no longer lists the process.
func TestLevelsCgroupV1RenamedUnderTheSamePath(t *testing.T) {
	t.Parallel()
	stat := "total_inactive_file 0\nhierarchical_memory_limit 536870912\n"
	tr := cgrouptest.New(t, v1Path, v1Mount).On("/cg", 49)
	tr.V1Level("/cg", noLimit, "3221225472", "total_inactive_file 0\nhierarchical_memory_limit "+noLimit+"\n")
	tr.V1Level("/cg/a", "536870912", "419430400", stat).V1Level("/cg/a/b", noLimit, "104857600", stat)
	tg := newTreeGuard(t, tr)
	require.Equal(t, int64(112)*mib, tg.Available())

	require.NoError(t, os.Rename(tr.Path("/cg/a/b"), tr.Path("/cg/a/b.old")))
	tr.V1Level("/cg/a/b", "67108864", "0", "total_inactive_file 0\nhierarchical_memory_limit 67108864\n")
	tr.File("/cg/a/b.old/tasks", "1\n")
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions())
	assert.Equal(t, int64(64)*mib, tg.Available(), "the new cgroup is read")
	assert.Equal(t, "/a/b", tg.Stats().Tightest)

	// The process is in neither: the sample fails after its one resolution.
	tr.File("/cg/a/b/tasks", "1\n")
	require.ErrorIs(t, tg.sample(), cgroup.ErrNotMember)
	assert.Equal(t, 3, tg.resolutions())
}

func TestLevelsFailedSampleInstallsNothing(t *testing.T) {
	t.Parallel()
	tr := newV2Tree(t)
	tg := newTreeGuard(t, tr)

	// A move that resolves and succeeds in reading, then fails on the host.
	tr.V2Level("/cg/a/c", "max", "0", "inactive_file 0\n")
	tr.SetCgroup("0::/a/c\n")
	tg.host.set(func(f *fakeReads) { f.hostErr = errRead })
	require.ErrorIs(t, tg.sample(), errRead)
	require.Equal(t, 2, tg.resolutions())

	tg.host.set(func(f *fakeReads) { f.hostErr = nil })
	require.NoError(t, tg.sample())
	assert.Equal(t, 3, tg.resolutions(), "nothing of the failed resolution was installed")
	require.NoError(t, tg.sample())
	assert.Equal(t, 3, tg.resolutions())
	assert.Equal(t, "/a/c", tg.Stats().Cgroups[0].Path, "the sample follows the move")
}

func TestLevelsProcCgroupUnreadableOnce(t *testing.T) {
	t.Parallel()
	tg := newTreeGuard(t, newV2Tree(t))

	tg.src.procErr.Store(true)
	require.ErrorIs(t, tg.sample(), errRead)
	assert.Equal(t, 1, tg.resolutions(), "it fails without resolving again")

	tg.src.procErr.Store(false)
	require.NoError(t, tg.sample())
	assert.Equal(t, 1, tg.resolutions(), "what is installed stayed")
}

func TestLevelsNoVisibleLevelIsInstalledAllTheSame(t *testing.T) {
	t.Parallel()
	tests := map[string]*cgrouptest.Tree{
		"no memory cgroup": cgrouptest.New(t, "", ""),
		"no mount":         cgrouptest.New(t, v2Path, "22 1 0:21 / /proc rw - proc proc rw\n"),
	}
	for name, tr := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tg := newTreeGuard(t, tr)
			reads := tr.MountinfoReads()
			require.NoError(t, tg.sample())
			assert.Equal(t, reads, tr.MountinfoReads(), "the next sample does not read mountinfo")
			assert.False(t, tg.Stats().CgroupVisible)
			assert.Equal(t, int64(8*gib), tg.Available())
		})
	}
}

// The memory controller is enabled for the process's own level while the guard runs, and a limit set on it:
// the path and the mounts stay as they were, and the level must not stay out of the readings.
func TestLevelsControllerEnabledInPlace(t *testing.T) {
	t.Parallel()
	tr := newV2Tree(t)
	tr.File("/cg/a/b/n/cgroup.controllers", "cpu io\n")
	tr.SetCgroup("0::/a/b/n\n")
	tg := newTreeGuard(t, tr)
	require.Equal(t, "/a/b", tg.Stats().Cgroups[0].Path, "a level without the controller gives no reading")
	require.Equal(t, uint64(gib), tg.Stats().Total)

	require.NoError(t, tg.sample())
	require.Equal(t, 1, tg.resolutions(), "a level still without the controller resolves nothing")

	tr.V2Level("/cg/a/b/n", "67108864", "1048576", "inactive_file 0\n")
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions(), "the levels are resolved again")
	assert.Equal(t, "/a/b/n", tg.Stats().Cgroups[0].Path)
	assert.Equal(t, uint64(64*mib), tg.Stats().Total, "the new limit is in the total")
	assert.False(t, tg.CanAllocate(128*mib), "a request above the new limit is refused")

	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions(), "and nothing is resolved again after that")
}

// A level that listed the memory controller and had no memory.max is taken for the real root.
// The root of a cgroup namespace reads so while its controller is switched off and on again:
// once the file is there, the level must not stay out of the readings.
func TestLevelsRootThatGainsMemoryFiles(t *testing.T) {
	t.Parallel()
	tr := newV2Tree(t)
	tg := newTreeGuard(t, tr)
	require.Len(t, tg.Stats().Cgroups, 2, "the level at the mount point gives no reading")
	require.NoError(t, tg.sample())
	require.Equal(t, 1, tg.resolutions(), "a level still without the file resolves nothing")

	tr.V2Level("/cg", "67108864", "1048576", "inactive_file 0\n")
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions(), "the levels are resolved again")
	require.Len(t, tg.Stats().Cgroups, 3)
	assert.Equal(t, uint64(64*mib), tg.Stats().Total, "the limit at the mount point is in the total")
}

func TestLevelsProcessMoves(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		to   string
		ok   bool
		leaf string
	}{
		{"to a sibling", "/a/c", true, "/a/c"},
		{"up to the parent", "/a", true, "/a"},
		{"to another branch", "/x", true, "/x"},
		{"down into a child without the memory controller", "/a/b/n", true, "/a/b"},
		{"to a cgroup whose own level is hidden", "/a/hidden", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tr := newV2Tree(t)
			tr.V2Level("/cg/a/c", "max", "0", "inactive_file 0\n").V2Level("/cg/x", "max", "0", "inactive_file 0\n")
			tr.File("/cg/a/b/n/cgroup.controllers", "cpu io\n")
			tg := newTreeGuard(t, tr)

			tr.SetCgroup("0::" + tt.to + "\n")
			err := tg.sample()
			if !tt.ok {
				require.ErrorIs(t, err, cgroup.ErrLostLevel)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.leaf, tg.Stats().Cgroups[0].Path)
		})
	}
}

// A guard leaves no descriptor open once it is closed, whatever its samples resolved, kept and dropped.
// It is not parallel: it counts the descriptors of the whole process.
func TestLevelsCloseLeavesNoDescriptor(t *testing.T) { //nolint:paralleltest // counts the descriptors of the process
	count := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		require.NoError(t, err)

		return len(entries)
	}
	before := count()

	tr := newV2Tree(t)
	tg := newTreeGuard(t, tr)
	// The directory of each of the three levels, and the three files of each of the two that have memory files.
	require.Equal(t, before+9, count())

	// A sample that resolves again and succeeds holds as many as the first.
	tr.File("/cg/a/b/memory.current", unreadable)
	tr.After("/cg", func() { tr.File("/cg/a/b/memory.current", "104857600\n") })
	require.NoError(t, tg.sample())
	require.Equal(t, before+9, count())

	// One that resolves again and fails holds none.
	tr.File("/cg/a/memory.current", unreadable)
	require.Error(t, tg.sample())
	require.Equal(t, before, count())

	tr.File("/cg/a/memory.current", "629145600\n")
	require.NoError(t, tg.sample())
	require.Equal(t, before+9, count())
	require.NoError(t, tg.Close())
	require.Equal(t, before, count())
}
