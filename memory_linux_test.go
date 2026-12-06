package oomori

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arloliu/oomori/internal/cgroup"
	"github.com/arloliu/oomori/internal/cgroup/cgrouptest"
	"github.com/arloliu/oomori/internal/hostmem"
)

// The constructed layouts: the process in /a/b, the whole hierarchy mounted at /cg.
const (
	v2Path  = "0::/a/b\n"
	v2Mount = "36 35 0:30 / /cg rw,nosuid,nodev,noexec,relatime shared:9 - cgroup2 cgroup2 rw\n"
	v1Path  = "11:memory:/a/b\n0::/a/b\n"
	v1Mount = "49 35 0:43 / /cg rw,nosuid,nodev,noexec,relatime shared:24 - cgroup cgroup rw,memory\n"

	noLimit = "9223372036854771712"
)

// machine is a host with 8 GiB of memory, 6 GiB of it available.
func machine() (total, available uint64, err error) {
	return 8 * gib, 6 * gib, nil
}

func kernelText(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(name)
	require.NoError(t, err)

	return string(data)
}

// both returns what the two functions give for one fixture, and checks what holds for every pair.
func both(t *testing.T, src cgroup.Source, host hostmem.Reader, limit string) (total, available uint64) {
	t.Helper()

	total, err := totalFrom(src, host, limit)
	require.NoError(t, err)
	available, err = availableFrom(src, host, limit)
	require.NoError(t, err)
	require.LessOrEqual(t, available, total)

	return total, available
}

// bothFail checks that the two functions return an error for one fixture, of one kind:
// both a mistake in a setting or neither.
// It returns that of the first.
func bothFail(t *testing.T, src cgroup.Source, host hostmem.Reader, limit string) error {
	t.Helper()

	_, err := totalFrom(src, host, limit)
	require.Error(t, err)
	_, err2 := availableFrom(src, host, limit)
	require.Error(t, err2)
	require.Equal(t, errors.Is(err, ErrInvalidConfig), errors.Is(err2, ErrInvalidConfig), "%v and %v", err, err2)

	return err
}

// v2Levels puts the real root, /a and /a/b under /cg.
func v2Levels(t *testing.T, aLimit, aUsage, bLimit, bUsage string) *cgrouptest.Tree {
	t.Helper()

	tr := cgrouptest.New(t, v2Path, v2Mount).On("/cg", 36)
	tr.File("/cg/cgroup.controllers", "cpu io memory\n")

	return tr.V2Level("/cg/a", aLimit, aUsage, "inactive_file 0\n").V2Level("/cg/a/b", bLimit, bUsage, "inactive_file 0\n")
}

// A container limited to 256 MiB, with every text as the guests recorded it.
func TestMemoryMeasuredContainers(t *testing.T) {
	t.Parallel()

	t.Run("cgroup v2, Linux 6.8", func(t *testing.T) {
		t.Parallel()

		const dir = "internal/cgroup/testdata/linux-6.8/"
		tr := cgrouptest.New(t, kernelText(t, dir+"cgroup.docker"), kernelText(t, dir+"mountinfo.docker")).On("/sys/fs/cgroup", 1691)
		tr.V2Level("/sys/fs/cgroup", "268435456", "2043904", kernelText(t, dir+"memory.stat"))
		host := func() (uint64, uint64, error) {
			return hostmem.FromMeminfo(strings.NewReader(kernelText(t, "internal/hostmem/testdata/linux-6.8/meminfo")))
		}

		total, available := both(t, tr, host, "")
		require.Equal(t, uint64(268435456), total)
		require.Equal(t, uint64(268435456-2043904), available)
	})

	t.Run("cgroup v1, Linux 5.4", func(t *testing.T) {
		t.Parallel()

		const dir = "internal/cgroup/testdata/linux-5.4/"
		tr := cgrouptest.New(t, kernelText(t, dir+"cgroup.docker"), kernelText(t, dir+"mountinfo.docker")).On("/sys/fs/cgroup/memory", 3001)
		tr.V1Level("/sys/fs/cgroup/memory", "268435456", "3125248", kernelText(t, dir+"memory.stat"))
		host := func() (uint64, uint64, error) {
			return hostmem.FromMeminfo(strings.NewReader(kernelText(t, "internal/hostmem/testdata/linux-5.4/meminfo")))
		}

		total, available := both(t, tr, host, "")
		require.Equal(t, uint64(268435456), total)
		require.Equal(t, uint64(268435456-3125248), available)
	})
}

// With no visible level only the terms of the host apply.
func TestMemoryHostTermsAlone(t *testing.T) {
	t.Parallel()

	const dir = "internal/cgroup/testdata/linux-5.4/"
	host := func() (uint64, uint64, error) {
		return hostmem.FromMeminfo(strings.NewReader(kernelText(t, "internal/hostmem/testdata/linux-5.4/meminfo")))
	}

	tests := []struct {
		name      string
		cgroup    string
		mountinfo string
	}{
		{"no memory cgroup in /proc/self/cgroup", "1:name=systemd:/a\n", v2Mount},
		{"no cgroup mount", v2Path, "35 25 0:29 / /sys ro - tmpfs tmpfs ro\n"},
		// The recorded mountinfo of the hybrid layout with the line of the memory controller taken out.
		{"hybrid layout without its memory mount", kernelText(t, dir+"cgroup.node"), strings.ReplaceAll(kernelText(t, dir+"mountinfo.node"), "rw,memory\n", "rw,pids\n")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			total, available := both(t, cgrouptest.New(t, tt.cgroup, tt.mountinfo), host, "")
			require.Equal(t, uint64(4013944*1024), total)
			require.Equal(t, uint64(2928744*1024), available)
		})
	}
}

func TestMemoryLevels(t *testing.T) {
	t.Parallel()

	t.Run("an ancestor with a lower limit than the leaf", func(t *testing.T) {
		t.Parallel()

		total, available := both(t, v2Levels(t, "536870912", "209715200", "1073741824", "104857600"), machine, "")
		require.Equal(t, uint64(512*mib), total)
		require.Equal(t, uint64(312*mib), available)
	})

	t.Run("every level unlimited", func(t *testing.T) {
		t.Parallel()

		total, available := both(t, v2Levels(t, "max", "209715200", "max", "104857600"), machine, "")
		require.Equal(t, uint64(8*gib), total)
		require.Equal(t, uint64(6*gib), available)
	})

	// cgroup v1 with three visible levels: the leaf reports the limit of its parent,
	// and the parent's limit is paired with the parent's usage, which is the larger one.
	t.Run("an unlimited leaf under a limited parent on cgroup v1", func(t *testing.T) {
		t.Parallel()

		stat := "total_inactive_file 0\nhierarchical_memory_limit 536870912\n"
		tr := cgrouptest.New(t, v1Path, v1Mount).On("/cg", 49)
		tr.V1Level("/cg", noLimit, "3221225472", "total_inactive_file 0\nhierarchical_memory_limit "+noLimit+"\n")
		tr.V1Level("/cg/a", "536870912", "419430400", stat).V1Level("/cg/a/b", noLimit, "104857600", stat)

		total, available := both(t, tr, machine, "")
		require.Equal(t, uint64(512*mib), total)
		require.Equal(t, uint64(112*mib), available)
	})

	// The kernel estimates MemAvailable; above MemTotal it counts as MemTotal, and a tighter level still decides.
	t.Run("MemAvailable above MemTotal", func(t *testing.T) {
		t.Parallel()

		host := func() (uint64, uint64, error) {
			return hostmem.FromMeminfo(strings.NewReader("MemTotal: 1048576 kB\nMemAvailable: 2097152 kB\n"))
		}

		total, available := both(t, cgrouptest.New(t, "", v2Mount), host, "")
		require.Equal(t, uint64(1*gib), total)
		require.Equal(t, uint64(1*gib), available)

		total, available = both(t, v2Levels(t, "max", "209715200", "536870912", "104857600"), host, "")
		require.Equal(t, uint64(512*mib), total)
		require.Equal(t, uint64(412*mib), available)
	})
}

func TestMemoryBound(t *testing.T) {
	t.Parallel()

	t.Run("a bound below the limit that was read", func(t *testing.T) {
		t.Parallel()

		total, available := both(t, v2Levels(t, "max", "209715200", "536870912", "104857600"), machine, "256Mi")
		require.Equal(t, uint64(256*mib), total)
		require.Equal(t, uint64(156*mib), available)
	})

	t.Run("a bound above the limit that was read", func(t *testing.T) {
		t.Parallel()

		total, available := both(t, v2Levels(t, "max", "209715200", "536870912", "104857600"), machine, "1Gi")
		require.Equal(t, uint64(512*mib), total)
		require.Equal(t, uint64(412*mib), available)
	})

	// The own level has no memory controller, so the usage is that of the level above it.
	t.Run("an own level without memory files", func(t *testing.T) {
		t.Parallel()

		tr := cgrouptest.New(t, v2Path, v2Mount).On("/cg", 36)
		tr.File("/cg/cgroup.controllers", "cpu io memory\n").File("/cg/a/b/cgroup.controllers", "cpu io\n")
		tr.V2Level("/cg/a", "max", "209715200", "inactive_file 0\n")

		total, available := both(t, tr, machine, "512Mi")
		require.Equal(t, uint64(512*mib), total)
		require.Equal(t, uint64(312*mib), available)
	})

	// No level gave a reading, so the usage is the used memory of the whole machine: 8 GiB less 6 GiB.
	t.Run("no reading at all", func(t *testing.T) {
		t.Parallel()

		total, available := both(t, cgrouptest.New(t, "", v2Mount), machine, "3Gi")
		require.Equal(t, uint64(3*gib), total)
		require.Equal(t, uint64(1*gib), available)
	})
}

// A value of the variable that is not a size is an error from both functions, before any file is read:
// neither the cgroup nor the machine is given here, and reading either would panic.
func TestMemoryRefusesBadBound(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"0", "-1", "lots", "1152921504606846977", "18446744073709551616", "512 Mi"} {
		err := bothFail(t, nil, nil, value)
		require.ErrorContains(t, err, "OOMORI_MEMORY_LIMIT", "%q", value)
		require.ErrorIs(t, err, ErrInvalidConfig, "%q", value)
	}
}

func TestMemoryErrors(t *testing.T) {
	t.Parallel()

	t.Run("a file of a level is missing", func(t *testing.T) {
		t.Parallel()

		tr := v2Levels(t, "max", "209715200", "536870912", "104857600")
		require.NoError(t, os.Remove(tr.Path("/cg/a/memory.current")))
		require.NotErrorIs(t, bothFail(t, tr, machine, ""), ErrInvalidConfig)
	})

	t.Run("a file of a level cannot be understood", func(t *testing.T) {
		t.Parallel()

		for _, file := range []string{"memory.current", "memory.max", "memory.stat"} {
			tr := v2Levels(t, "max", "209715200", "536870912", "104857600")
			tr.File("/cg/a/"+file, "lots of it\n")
			require.NotErrorIs(t, bothFail(t, tr, machine, ""), ErrInvalidConfig, file)
		}
	})

	t.Run("memory.use_hierarchy of 0", func(t *testing.T) {
		t.Parallel()

		stat := "total_inactive_file 0\nhierarchical_memory_limit 536870912\n"
		for _, dir := range []string{"/cg/a/b", "/cg/a"} {
			tr := cgrouptest.New(t, v1Path, v1Mount).On("/cg", 49)
			tr.V1Level("/cg", noLimit, "3221225472", stat).V1Level("/cg/a", "536870912", "419430400", stat).V1Level("/cg/a/b", noLimit, "104857600", stat)
			tr.File(dir+"/memory.use_hierarchy", "0\n")

			err := bothFail(t, tr, machine, "")
			require.ErrorIs(t, err, cgroup.ErrNoHierarchy, dir)
			require.NotErrorIs(t, err, ErrInvalidConfig, dir)
		}
	})

	t.Run("the machine cannot be read", func(t *testing.T) {
		t.Parallel()

		broken := errors.New("no meminfo")
		host := func() (uint64, uint64, error) { return 0, 0, broken }
		err := bothFail(t, v2Levels(t, "max", "1", "max", "1"), host, "")
		require.ErrorIs(t, err, broken)
		require.NotErrorIs(t, err, ErrInvalidConfig)
	})

	t.Run("a path outside the cgroup namespace", func(t *testing.T) {
		t.Parallel()

		require.NotErrorIs(t, bothFail(t, cgrouptest.New(t, "0::/../a\n", v2Mount), machine, ""), ErrInvalidConfig)
	})
}

// The variable reaches both exported functions.
// It is not parallel: it sets the environment of the process.
func TestExportedFunctionsReadTheVariable(t *testing.T) {
	t.Setenv(envLimit, "1.5Gi")

	_, err := TotalMemory()
	require.ErrorContains(t, err, "OOMORI_MEMORY_LIMIT")
	require.ErrorIs(t, err, ErrInvalidConfig)
	_, err = AvailableMemory()
	require.ErrorContains(t, err, "OOMORI_MEMORY_LIMIT")
	require.ErrorIs(t, err, ErrInvalidConfig)
}

// A call leaves no descriptor open, whether it succeeds or fails.
// It is not parallel: it counts the descriptors of the whole process.
func TestMemoryClosesDescriptors(t *testing.T) {
	count := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		require.NoError(t, err)

		return len(entries)
	}
	before := count()

	_, _ = both(t, v2Levels(t, "max", "209715200", "536870912", "104857600"), machine, "")
	require.Equal(t, before, count())

	tr := v2Levels(t, "max", "209715200", "536870912", "104857600")
	require.NoError(t, os.Remove(tr.Path("/cg/a/b/memory.stat")))
	_ = bothFail(t, tr, machine, "")
	require.Equal(t, before, count())

	tr = v2Levels(t, "max", "209715200", "536870912", "104857600").File("/cg/a/memory.current", "max\n")
	_ = bothFail(t, tr, machine, "")
	require.Equal(t, before, count())
}

// termsFrom takes one set of readings from a source of cgroup files and a reader of the machine.
func termsFrom(src cgroup.Source, host hostmem.Reader, limit string) (terms, error) {
	return readTerms(func() ([]cgroup.Reading, error) { return cgroup.ReadOnce(src) }, host, limit)
}

func totalFrom(src cgroup.Source, host hostmem.Reader, limit string) (uint64, error) {
	t, err := termsFrom(src, host, limit)
	if err != nil {
		return 0, err
	}

	return t.total(), nil
}

func availableFrom(src cgroup.Source, host hostmem.Reader, limit string) (uint64, error) {
	t, err := termsFrom(src, host, limit)
	if err != nil {
		return 0, err
	}

	return t.rawAvailable(), nil
}
