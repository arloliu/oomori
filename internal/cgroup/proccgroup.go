package cgroup

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// ProcCgroup is what /proc/self/cgroup says about the memory cgroup of a process.
type ProcCgroup struct {
	// Version is 1 or 2.
	// It is 0 when the file has neither a line of the memory controller nor a 0:: line,
	// and then no cgroup level is visible.
	Version int
	// Path is the cgroup of the process in that hierarchy, as the kernel wrote it.
	// It is not validated here.
	Path string
}

// ParseProcCgroup parses the text of /proc/self/cgroup.
//
// A line of the memory controller means cgroup v1, even beside a 0:: line, which the hybrid layout has too.
// Otherwise a 0:: line means cgroup v2.
//
// Returns:
//   - ProcCgroup: the version and the path; the zero value when neither line is there
//   - error: a line that is not hierarchy-ID:controllers:path, two lines for one version,
//     or a file larger than the bound
func ParseProcCgroup(r io.Reader) (ProcCgroup, error) {
	text, err := readBounded(r, maxProcCgroup)
	if err != nil {
		return ProcCgroup{}, fmt.Errorf("/proc/self/cgroup: %w", err)
	}
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return ProcCgroup{}, nil
	}

	var v1, v2 []string
	for line := range strings.SplitSeq(text, "\n") {
		// The path is the rest of the line: a cgroup name may contain a colon.
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 {
			return ProcCgroup{}, fmt.Errorf("/proc/self/cgroup: line %q does not have three fields", line)
		}
		if _, err := strconv.ParseUint(f[0], 10, 31); err != nil {
			return ProcCgroup{}, fmt.Errorf("/proc/self/cgroup: hierarchy ID of line %q: %w", line, err)
		}
		if hasName(f[1], "memory") {
			v1 = append(v1, f[2])
		} else if f[0] == "0" && f[1] == "" {
			v2 = append(v2, f[2])
		}
	}

	switch {
	case len(v1) > 1 || len(v2) > 1:
		return ProcCgroup{}, errors.New("/proc/self/cgroup: two lines for one cgroup version")
	case len(v1) == 1:
		return ProcCgroup{Version: 1, Path: v1[0]}, nil
	case len(v2) == 1:
		return ProcCgroup{Version: 2, Path: v2[0]}, nil
	default:
		return ProcCgroup{}, nil
	}
}

// hasName reports whether name is one whole entry of a comma-separated list,
// so that memory_recursiveprot is not taken for memory.
func hasName(list, name string) bool {
	return slices.Contains(strings.Split(list, ","), name)
}
