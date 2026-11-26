package oomori

import (
	"io"
	"os"

	"github.com/arloliu/oomori/internal/cgroup"
)

// TotalMemory returns the most memory the process can use, in bytes.
//
// It is the least of the memory of the machine, the limit of every cgroup level the process can see,
// on cgroup v1 and v2, and the upper bound in the environment variable OOMORI_MEMORY_LIMIT when that is set.
// With no cgroup, with no limit, or with a limit above the memory of the machine, it is the memory of the machine.
//
// It reads files on every call and is not meant for a hot path.
// A limit on a cgroup level the process cannot see is not in the result.
// Its signature is that of a limit provider of automemlimit.
//
// Returns:
//   - uint64: the total, in bytes
//   - error: a file that cannot be read or understood, a cgroup that cannot be resolved,
//     cgroup v1 with memory.use_hierarchy of 0, or a value of OOMORI_MEMORY_LIMIT that is not a size from 1 to 2^60 bytes
func TotalMemory() (uint64, error) {
	return totalFrom(cgroup.Proc, procMeminfo, os.Getenv(envLimit))
}

// AvailableMemory returns how much memory is left to the process now, in bytes.
//
// It is the least room over the machine, every cgroup level the process can see
// and the upper bound in OOMORI_MEMORY_LIMIT when that is set.
// Page cache that can be dropped does not count as used.
// It is 0, and not an error, when a level is at or over its limit.
// It subtracts no safety margin and does not look at the Go runtime.
//
// It reads files on every call and is not meant for a hot path.
// The usage of a cgroup level the process cannot see is not in the result, so the number can be optimistic.
//
// Returns:
//   - uint64: the available amount, in bytes, never more than TotalMemory returns from the same readings
//   - error: the errors of TotalMemory
func AvailableMemory() (uint64, error) {
	return availableFrom(cgroup.Proc, procMeminfo, os.Getenv(envLimit))
}

func totalFrom(src cgroup.Source, host hostReader, limit string) (uint64, error) {
	t, err := readTerms(src, host, limit)
	if err != nil {
		return 0, err
	}

	return t.total(), nil
}

func availableFrom(src cgroup.Source, host hostReader, limit string) (uint64, error) {
	t, err := readTerms(src, host, limit)
	if err != nil {
		return 0, err
	}

	return t.rawAvailable(), nil
}

// readTerms takes one set of readings: the bound, the levels of the cgroup, and the machine.
// The bound is validated before any file is read, so a bad value is an error on every host.
func readTerms(src cgroup.Source, host hostReader, limit string) (terms, error) {
	var t terms
	var err error
	if t.bound, err = envBound(limit); err != nil {
		return terms{}, err
	}

	res, err := cgroup.Resolve(src)
	if err != nil {
		return terms{}, err
	}
	defer func() { _ = res.Close() }()

	if t.levels, err = res.Read(); err != nil {
		return terms{}, err
	}
	if t.hostTotal, t.hostAvailable, err = host(); err != nil {
		return terms{}, err
	}

	return t, nil
}

// procMeminfo is the hostReader of Linux.
func procMeminfo() (total, available uint64, err error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = f.Close() }()

	return hostFromMeminfo(f)
}

// hostFromMeminfo returns the memory of the machine from the text of /proc/meminfo.
func hostFromMeminfo(r io.Reader) (total, available uint64, err error) {
	mi, err := parseMeminfo(r)
	if err != nil {
		return 0, 0, err
	}

	return mi.bytes()
}
