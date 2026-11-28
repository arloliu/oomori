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
	*guard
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
		levels:  &cgroupLevels{src: tg.src},
		host:    tg.host.host,
		runtime: tg.host.runtime,
		clock:   tg.clock,
	}
	g, err := newGuard(s, "", []Option{WithSafetyMargin(0), WithInterval(100 * time.Millisecond)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = g.Close() })
	tg.guard = g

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

func TestLevelsFileRemovedDuringASampleResolvesOnce(t *testing.T) {
	t.Parallel()
	tr := newV2Tree(t)
	tg := newTreeGuard(t, tr)

	require.NoError(t, os.Remove(tr.Path("/cg/a/b/memory.current")))
	// The file is back by the time the resolution checks it.
	tr.After("/cg", func() { tr.File("/cg/a/b/memory.current", "104857600\n") })
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions(), "one resolution, then every file read anew")

	require.NoError(t, os.Remove(tr.Path("/cg/a/b/memory.current")))
	require.Error(t, tg.sample())
	assert.Equal(t, 3, tg.resolutions(), "gone for good: it fails after that one attempt")
}

func TestLevelsHiddenLevelsFailUntilRestored(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		hide    string
		restore func(tr *cgrouptest.Tree)
	}{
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
			live := reserve(t, tg.guard, 100*mib)
			released := reserve(t, tg.guard, 50*mib)
			released.Release()
			available := tg.Available()

			require.NoError(t, os.RemoveAll(tr.Path(tt.hide)))
			for i := range 2 {
				require.ErrorIs(t, tg.sample(), errLostLevel)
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
	require.NoError(t, os.Remove(tr.Path("/cg/a/b/memory.current")))
	require.NoError(t, tg.sample())
	assert.Equal(t, 2, tg.resolutions())
	assert.Len(t, tg.Stats().Levels, 2, "every level stays visible")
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
			levels:  &cgroupLevels{src: tr},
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
	assert.Equal(t, "/a/c", tg.Stats().Levels[0].Path, "the sample follows the move")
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
				require.ErrorIs(t, err, errLostLevel)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.leaf, tg.Stats().Levels[0].Path)
		})
	}
}

// resolution returns a resolution whose levels have the given paths, the process's own first.
func resolution(path string, levels ...string) *cgroup.Resolution {
	res := &cgroup.Resolution{Version: 2, Path: path}
	for _, p := range levels {
		res.Levels = append(res.Levels, cgroup.Level{Path: p})
	}

	return res
}

func TestLevelsLossRule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		baseline *cgroup.Resolution
		now      *cgroup.Resolution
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
			c := &cgroupLevels{installed: tt.baseline}
			c.commit()
			err := c.lost(tt.now)
			if tt.lost {
				require.ErrorIs(t, err, errLostLevel)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
