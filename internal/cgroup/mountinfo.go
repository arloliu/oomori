package cgroup

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Mount is the part of one entry of /proc/self/mountinfo that the resolution decides on.
// Two reads of the file show the same mount when the two values are equal.
type Mount struct {
	// ID is the mount ID, which the fdinfo of a file opened on the mount repeats.
	ID int
	// Root is the directory of the file system that the mount shows, with its escapes decoded.
	Root string
	// Point is where the mount is, with its escapes decoded.
	Point string
	// FSType is cgroup for cgroup v1 and cgroup2 for cgroup v2.
	FSType string
	// Options are the options of the file system, which name the controllers of a cgroup v1 mount.
	Options string
}

// ParseMountinfo parses the text of /proc/self/mountinfo.
//
// Returns:
//   - []Mount: every entry, of any file system type, in the order of the file
//   - error: a line it cannot parse, or a file larger than the bound;
//     a line is never left out, because a cgroup mount that goes missing would hide a limit
func ParseMountinfo(r io.Reader) ([]Mount, error) {
	text, err := readBounded(r, maxMountinfo)
	if err != nil {
		return nil, fmt.Errorf("mountinfo: %w", err)
	}
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil, nil
	}

	var mounts []Mount
	for line := range strings.SplitSeq(text, "\n") {
		m, err := parseMount(line)
		if err != nil {
			return nil, fmt.Errorf("mountinfo: line %d: %w", len(mounts)+1, err)
		}
		mounts = append(mounts, m)
	}

	return mounts, nil
}

// ParseMountID parses the text of /proc/self/fdinfo/<fd> and returns the ID of the mount the open file is on.
//
// Returns:
//   - int: the mount ID
//   - error: no mnt_id line, an ID that is not a number an int holds, or a file larger than the bound
func ParseMountID(r io.Reader) (int, error) {
	text, err := readBounded(r, maxFdinfo)
	if err != nil {
		return 0, fmt.Errorf("fdinfo: %w", err)
	}
	for line := range strings.SplitSeq(text, "\n") {
		v, ok := strings.CutPrefix(line, "mnt_id:")
		if !ok {
			continue
		}
		id, err := mountID(strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("fdinfo: %w", err)
		}

		return id, nil
	}

	return 0, errors.New("fdinfo: no mnt_id line")
}

// parseMount parses one line of mountinfo:
// the mount ID, the parent ID, the device, the root, the mount point, the mount options, any optional fields,
// a separator, then the file system type, the mount source and the options of the file system.
func parseMount(line string) (Mount, error) {
	// Every field before the separator is escaped, and the root and the mount point start with a slash,
	// so the first lone hyphen is the separator.
	before, after, ok := strings.Cut(line, " - ")
	if !ok {
		return Mount{}, errors.New("no separator")
	}
	f := strings.Split(before, " ")
	if len(f) < 6 {
		return Mount{}, fmt.Errorf("%d fields before the separator, fewer than 6", len(f))
	}
	id, err := mountID(f[0])
	if err != nil {
		return Mount{}, err
	}
	// The mount source can be empty, and some file systems write a space in their options,
	// so the fields after the separator are cut one at a time.
	fstype, rest, ok := strings.Cut(after, " ")
	if !ok || fstype == "" {
		return Mount{}, errors.New("no file system type")
	}
	// The kernel always writes rw or ro there, and a cgroup v1 mount is chosen by its options:
	// a line cut short before them must not read as a mount without the memory controller.
	_, options, ok := strings.Cut(rest, " ")
	if !ok || options == "" {
		return Mount{}, errors.New("no options of the file system")
	}

	return Mount{ID: id, Root: unescape(f[3]), Point: unescape(f[4]), FSType: fstype, Options: options}, nil
}

// unescape decodes the octal escapes mountinfo uses for a space, a tab, a newline and a backslash.
// A backslash that starts no such escape is kept as it is.
// The kernel does not write one, and the path is not trusted either way:
// the resolution asks the kernel which mount each directory it opens is on.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3

				continue
			}
		}
		b.WriteByte(s[i])
	}

	return b.String()
}
