package cgroup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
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
	// The path of each version and how many lines had one; the path is copied out of the text, which is used again.
	var path [3]string
	var lines [3]int
	err := WithText(r, maxProcCgroup, func(text []byte) error {
		text = bytes.TrimSuffix(text, newline)
		if len(text) == 0 {
			return nil
		}
		for line := range bytes.SplitSeq(text, newline) {
			// The path is the rest of the line: a cgroup name may contain a colon.
			id, rest, ok := bytes.Cut(line, []byte(":"))
			controllers, p, ok2 := bytes.Cut(rest, []byte(":"))
			if !ok || !ok2 {
				return fmt.Errorf("line %q does not have three fields", line)
			}
			if _, err := strconv.ParseUint(string(id), 10, 31); err != nil {
				return fmt.Errorf("hierarchy ID of line %q: %w", line, err)
			}
			version := 0
			if hasName(controllers, "memory") {
				version = 1
			} else if string(id) == "0" && len(controllers) == 0 {
				version = 2
			}
			if version != 0 {
				if lines[version]++; lines[version] == 1 {
					path[version] = string(p)
				}
			}
		}

		return nil
	})
	if err != nil {
		return ProcCgroup{}, fmt.Errorf("/proc/self/cgroup: %w", err)
	}

	switch {
	case lines[1] > 1 || lines[2] > 1:
		return ProcCgroup{}, errors.New("/proc/self/cgroup: two lines for one cgroup version")
	case lines[1] == 1:
		return ProcCgroup{Version: 1, Path: path[1]}, nil
	case lines[2] == 1:
		return ProcCgroup{Version: 2, Path: path[2]}, nil
	default:
		return ProcCgroup{}, nil
	}
}

// hasName reports whether name is one whole entry of a comma-separated list,
// so that memory_recursiveprot is not taken for memory.
func hasName(list []byte, name string) bool {
	for entry := range bytes.SplitSeq(list, []byte(",")) {
		if string(entry) == name {
			return true
		}
	}

	return false
}
