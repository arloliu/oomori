package cgroup

import (
	"bytes"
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
	values := make([]uint64, len(keys))
	found := make([]bool, len(keys))
	err := WithText(r, maxStat, func(text []byte) error {
		for line := range bytes.SplitSeq(text, newline) {
			key, value, _ := bytes.Cut(line, []byte(" "))
			i := slices.IndexFunc(keys, func(k string) bool { return k == string(key) })
			if i < 0 {
				continue
			}
			if found[i] {
				return fmt.Errorf("key %q is there twice", key)
			}
			v, err := number(value)
			if err != nil {
				return fmt.Errorf("key %q: %w", key, err)
			}
			values[i], found[i] = v, true
		}
		if i := slices.Index(found, false); i >= 0 {
			return fmt.Errorf("no key %q", keys[i])
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("memory.stat: %w", err)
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
func ParseNumber(r io.Reader) (n uint64, err error) {
	err = WithText(r, maxValue, func(text []byte) error {
		n, err = number(bytes.TrimSuffix(text, newline))

		return err
	})

	return n, err
}

// ParseMax parses the text of memory.max, which holds a number of bytes or the word max.
//
// Returns:
//   - n: the limit, and 0 when there is none
//   - unlimited: true when the file holds max
//   - error: anything else, or a file larger than the bound
func ParseMax(r io.Reader) (n uint64, unlimited bool, err error) {
	err = WithText(r, maxValue, func(text []byte) error {
		text = bytes.TrimSuffix(text, newline)
		if unlimited = string(text) == "max"; unlimited {
			return nil
		}
		n, err = number(text)

		return err
	})

	return n, unlimited, err
}

// ParseUseHierarchy parses the text of memory.use_hierarchy of cgroup v1.
//
// Returns:
//   - bool: true for 1, where the limit of a level applies to the levels below it, and false for 0
//   - error: anything but 0 or 1, or a file larger than the bound
func ParseUseHierarchy(r io.Reader) (on bool, err error) {
	err = WithText(r, maxValue, func(text []byte) error {
		switch string(bytes.TrimSuffix(text, newline)) {
		case "1":
			on = true
		case "0":
		default:
			return fmt.Errorf("value %q is neither 0 nor 1", text)
		}

		return nil
	})

	return on, err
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
	// A name the kernel writes is printable; a damaged "memory" must not read as another controller.
	if i := strings.IndexFunc(text, func(r rune) bool { return r < ' ' || r == 0x7f }); i >= 0 {
		return nil, fmt.Errorf("a control character at byte %d", i)
	}

	return strings.Fields(text), nil
}

// ParseTasks parses the text of tasks of cgroup v1, one thread ID a line, and reports whether tid is among them.
//
// Returns:
//   - bool: whether the file lists tid
//   - error: a line that is not a thread ID, or a file larger than the bound
func ParseTasks(r io.Reader, tid int) (found bool, err error) {
	err = WithText(r, maxTasks, func(text []byte) error {
		if len(text) == 0 {
			return nil
		}
		for line := range bytes.SplitSeq(bytes.TrimSuffix(text, newline), newline) {
			n, err := strconv.Atoi(string(line))
			if err != nil || n <= 0 {
				found = false

				return fmt.Errorf("line %q is not a thread ID", line)
			}
			found = found || n == tid
		}

		return nil
	})

	return found, err
}
