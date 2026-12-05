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
	"sync"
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

// scratch holds the buffers that the files of every sample are read into:
// a sample that allocated what it read left about 25 KiB of garbage, and the guard returns memory by the garbage it estimates.
var scratch = sync.Pool{New: func() any {
	b := make([]byte, 0, 4096)

	return &b
}}

var newline = []byte("\n")

// WithText reads everything r holds into a buffer that is used again and calls parse with it.
// The text is valid only until parse returns, so parse copies what it keeps.
//
// Returns:
//   - error: a failed read, errTooLarge when r holds more than limit bytes, or what parse returned
func WithText(r io.Reader, limit int, parse func(text []byte) error) error {
	p, _ := scratch.Get().(*[]byte)
	defer scratch.Put(p)
	b := (*p)[:0]
	for {
		if len(b) == cap(b) {
			b = append(b, 0)[:len(b)]
		}
		n, err := r.Read(b[len(b):min(cap(b), limit+1)])
		b = b[:len(b)+n]
		// Before the end of the file is looked at: a reader may return its last bytes together with io.EOF.
		if len(b) > limit {
			*p = b

			return fmt.Errorf("%w of %d bytes", errTooLarge, limit)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			*p = b

			return err
		}
	}
	*p = b

	return parse(b)
}

// number parses a whole number in base 10; a number of the kernel fits the buffer the conversion has on the stack.
func number(text []byte) (uint64, error) {
	return strconv.ParseUint(string(text), 10, 64)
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
