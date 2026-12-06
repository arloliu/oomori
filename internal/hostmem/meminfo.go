package hostmem

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"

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
	keys := [2]string{"MemTotal", "MemAvailable"}
	var values [2]uint64
	var found [2]bool
	err := cgroup.WithText(r, maxMeminfo, func(text []byte) error {
		for line := range bytes.SplitSeq(text, []byte("\n")) {
			key, rest, _ := bytes.Cut(line, []byte(":"))
			i := 0
			for i < len(keys) && keys[i] != string(key) {
				i++
			}
			if i == len(keys) {
				continue
			}
			if found[i] {
				return fmt.Errorf("%s is there twice", key)
			}
			// The fields are counted without a slice of them, which a sample would allocate twice.
			var f [2][]byte
			n := 0
			for field := range bytes.FieldsSeq(rest) {
				if n < len(f) {
					f[n] = field
				}
				n++
			}
			if n != 2 || string(f[1]) != "kB" {
				return fmt.Errorf("line %q is not a number of kB", line)
			}
			v, err := strconv.ParseUint(string(f[0]), 10, 64)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			values[i], found[i] = v, true
		}
		for i, ok := range found {
			if !ok {
				return errors.New("no " + keys[i])
			}
		}

		return nil
	})
	if err != nil {
		return meminfo{}, fmt.Errorf("/proc/meminfo: %w", err)
	}

	return meminfo{totalKB: values[0], availableKB: values[1]}, nil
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

// FromMeminfo returns the memory of the machine from the text of /proc/meminfo.
//
// Returns:
//   - total: MemTotal, in bytes
//   - available: MemAvailable, in bytes, never more than total
//   - error: a text that cannot be read or understood, or an amount above 2^60 bytes
func FromMeminfo(r io.Reader) (total, available uint64, err error) {
	mi, err := parseMeminfo(r)
	if err != nil {
		return 0, 0, err
	}

	return mi.bytes()
}
