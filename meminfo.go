package oomori

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/arloliu/oomori/internal/cgroup"
)

// maxMeminfo is the most that is read from /proc/meminfo, in bytes.
// Linux 6.8 writes 55 lines, about 1.5 KiB.
const maxMeminfo = 64 << 10

// meminfo holds the two lines of /proc/meminfo that the formulas use, in kB as the kernel writes them.
type meminfo struct {
	totalKB     uint64
	availableKB uint64
}

// parseMeminfo parses the text of /proc/meminfo.
//
// Only MemTotal and MemAvailable are judged.
// The file has lines without a unit and lines larger than any memory,
// and a parser that judged every line would fail on a healthy system.
//
// Returns:
//   - meminfo: the two values, in kB
//   - error: one of the two lines missing or there twice, a value that is not a number,
//     a unit other than kB, or a file larger than the bound
func parseMeminfo(r io.Reader) (meminfo, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxMeminfo+1))
	if err != nil {
		return meminfo{}, fmt.Errorf("/proc/meminfo: %w", err)
	}
	if len(data) > maxMeminfo {
		return meminfo{}, fmt.Errorf("/proc/meminfo: larger than the bound of %d bytes", maxMeminfo)
	}

	var mi meminfo
	keys := []string{"MemTotal", "MemAvailable"}
	values := []*uint64{&mi.totalKB, &mi.availableKB}
	found := make([]bool, len(keys))
	for line := range strings.SplitSeq(string(data), "\n") {
		key, rest, _ := strings.Cut(line, ":")
		i := slices.Index(keys, key)
		if i < 0 {
			continue
		}
		if found[i] {
			return meminfo{}, fmt.Errorf("/proc/meminfo: %s is there twice", key)
		}
		f := strings.Fields(rest)
		if len(f) != 2 || f[1] != "kB" {
			return meminfo{}, fmt.Errorf("/proc/meminfo: line %q is not a number of kB", line)
		}
		if *values[i], err = strconv.ParseUint(f[0], 10, 64); err != nil {
			return meminfo{}, fmt.Errorf("/proc/meminfo: %s: %w", key, err)
		}
		found[i] = true
	}
	for i, ok := range found {
		if !ok {
			return meminfo{}, errors.New("/proc/meminfo: no " + keys[i])
		}
	}

	return mi, nil
}

// bytes converts the two values to bytes.
//
// Returns:
//   - total: MemTotal
//   - available: MemAvailable, and MemTotal when the kernel reports more available than there is,
//     so that the room left on the host never exceeds its memory
//   - error: a product that does not fit uint64, or an amount above 2^60 bytes
func (m meminfo) bytes() (total, available uint64, err error) {
	// The kernel's kB is 1024 bytes.
	const kB = 1024
	if m.totalKB > math.MaxUint64/kB || m.availableKB > math.MaxUint64/kB {
		return 0, 0, errors.New("/proc/meminfo: a number of kB does not fit uint64 in bytes")
	}
	total, available = m.totalKB*kB, m.availableKB*kB
	if err := cgroup.CheckBytes("MemTotal", total); err != nil {
		return 0, 0, err
	}
	if err := cgroup.CheckBytes("MemAvailable", available); err != nil {
		return 0, 0, err
	}

	return total, min(available, total), nil
}
