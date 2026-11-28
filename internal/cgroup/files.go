package cgroup

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// ParseStat parses the text of memory.stat and returns the values of the keys asked for.
//
// Only those keys are judged.
// The file has other lines whose values are no amount of memory or are a "no limit" number,
// and a parser that judged every line would fail on a healthy system.
//
// Parameters:
//   - keys: the keys a formula needs, each a whole word of the file
//
// Returns:
//   - []uint64: the values, in the order of keys
//   - error: a key the file lacks or has twice, a value that is not a number, or a file larger than the bound;
//     a missing key is never 0
func ParseStat(r io.Reader, keys ...string) ([]uint64, error) {
	text, err := readBounded(r, maxStat)
	if err != nil {
		return nil, fmt.Errorf("memory.stat: %w", err)
	}

	values := make([]uint64, len(keys))
	found := make([]bool, len(keys))
	for line := range strings.SplitSeq(text, "\n") {
		key, value, _ := strings.Cut(line, " ")
		i := slices.Index(keys, key)
		if i < 0 {
			continue
		}
		if found[i] {
			return nil, fmt.Errorf("memory.stat: key %q is there twice", key)
		}
		v, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("memory.stat: key %q: %w", key, err)
		}
		values[i], found[i] = v, true
	}
	if i := slices.Index(found, false); i >= 0 {
		return nil, fmt.Errorf("memory.stat: no key %q", keys[i])
	}

	return values, nil
}

// ParseNumber parses the text of a file that holds one number of bytes,
// such as memory.current, memory.usage_in_bytes and memory.limit_in_bytes.
//
// It does not recognise "no limit": cgroup v1 writes that as a number, which the caller tests.
//
// Returns:
//   - uint64: the number
//   - error: anything but one whole number in base 10 with an optional newline after it,
//     or a file larger than the bound
func ParseNumber(r io.Reader) (uint64, error) {
	text, err := readBounded(r, maxValue)
	if err != nil {
		return 0, err
	}

	return strconv.ParseUint(strings.TrimSuffix(text, "\n"), 10, 64)
}

// ParseMax parses the text of memory.max, which holds a number of bytes or the word max.
//
// Returns:
//   - n: the limit, and 0 when there is none
//   - unlimited: true when the file holds max
//   - error: anything else, or a file larger than the bound
func ParseMax(r io.Reader) (n uint64, unlimited bool, err error) {
	text, err := readBounded(r, maxValue)
	if err != nil {
		return 0, false, err
	}
	text = strings.TrimSuffix(text, "\n")
	if text == "max" {
		return 0, true, nil
	}
	n, err = strconv.ParseUint(text, 10, 64)

	return n, false, err
}

// ParseUseHierarchy parses the text of memory.use_hierarchy of cgroup v1.
//
// Returns:
//   - bool: true for 1, where the limit of a level applies to the levels below it, and false for 0
//   - error: anything but 0 or 1, or a file larger than the bound
func ParseUseHierarchy(r io.Reader) (bool, error) {
	text, err := readBounded(r, maxValue)
	if err != nil {
		return false, err
	}
	switch strings.TrimSuffix(text, "\n") {
	case "1":
		return true, nil
	case "0":
		return false, nil
	}

	return false, fmt.Errorf("value %q is neither 0 nor 1", text)
}

// ParseControllers parses the text of cgroup.controllers of cgroup v2: one line of names separated by spaces.
//
// Returns:
//   - []string: the controllers the cgroup has; none for an empty file
//   - error: more than one line, or a file larger than the bound
func ParseControllers(r io.Reader) ([]string, error) {
	text, err := readBounded(r, maxControllers)
	if err != nil {
		return nil, err
	}
	text = strings.TrimSuffix(text, "\n")
	if strings.Contains(text, "\n") {
		return nil, errors.New("more than one line")
	}

	return strings.Fields(text), nil
}

// ParseTasks parses the text of tasks of cgroup v1, one thread ID a line, and reports whether tid is among them.
//
// Returns:
//   - bool: whether the file lists tid
//   - error: a line that is not a thread ID, or a file larger than the bound
func ParseTasks(r io.Reader, tid int) (bool, error) {
	text, err := readBounded(r, maxTasks)
	if err != nil {
		return false, err
	}
	if text == "" {
		return false, nil
	}
	found := false
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		n, err := strconv.Atoi(line)
		if err != nil || n <= 0 {
			return false, fmt.Errorf("line %q is not a thread ID", line)
		}
		found = found || n == tid
	}

	return found, nil
}
