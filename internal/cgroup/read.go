// Package cgroup reads the memory cgroup of a process: where it is, and the limit and usage of each of its levels.
//
// The parsers take the text of one kernel file from a reader.
// The contents of these files differ between kernel versions and container runtimes,
// so each parser bounds what it reads and returns an error on input it does not understand.
package cgroup

import (
	"errors"
	"fmt"
	"io"
	"strconv"
)

// The most that is read from each file, in bytes.
// A file larger than its bound is an error: a parse of the part that fitted could drop the line that matters.
const (
	// One line per hierarchy, each with a path no longer than a path can be.
	maxProcCgroup = 256 << 10
	// A node with about 1100 mounts has about 300 KiB.
	maxMountinfo = 16 << 20
	maxFdinfo    = 64 << 10
	// cgroup v2 on Linux 6.8 writes 56 lines, about 1.2 KiB.
	maxStat        = 64 << 10
	maxControllers = 4 << 10
	// Eight bytes a thread at most, for about 130000 threads.
	maxTasks = 1 << 20
	// A file that holds one number: 20 digits and a newline at most.
	maxValue = 128
)

// errTooLarge is returned for a file that is larger than its bound.
var errTooLarge = errors.New("file is larger than the bound on what is read")

// readBounded returns everything r holds, and an error when that is more than limit bytes.
func readBounded(r io.Reader, limit int) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit {
		return "", fmt.Errorf("%w of %d bytes", errTooLarge, limit)
	}

	return string(data), nil
}

// mountID parses a mount ID as mountinfo and fdinfo write it.
// The kernel keeps it in an int, so a number that is negative or does not fit one is an error.
func mountID(s string) (int, error) {
	id, err := strconv.ParseUint(s, 10, 31)
	if err != nil {
		return 0, fmt.Errorf("mount ID: %w", err)
	}

	return int(id), nil
}
