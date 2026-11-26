package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// mount is the part of one mountinfo entry that a resolver decides on.
// Two reads of mountinfo show the same mount when the two values are equal.
type mount struct {
	id      int
	root    string
	point   string
	fstype  string
	options string
}

// candidate is a mount that can show levels of the process:
// the level at its root, and one more for every component of rest.
type candidate struct {
	mount

	rest []string
}

// located is what the text of /proc/self/cgroup and of mountinfo decides, before anything is opened.
type located struct {
	version int
	path    string
	cands   []candidate
}

// fileSet names the files a level is read through, as the design lists them for one cgroup version.
type fileSet struct {
	all   []string
	usage string
	// anon is the key of memory.stat that grows when the process writes to new anonymous memory.
	anon string
}

func filesOf(version int) fileSet {
	if version == 1 {
		return fileSet{
			all:   []string{"memory.limit_in_bytes", "memory.usage_in_bytes", "memory.stat", "memory.use_hierarchy"},
			usage: "memory.usage_in_bytes",
			anon:  "rss",
		}
	}

	return fileSet{
		all:   []string{"cgroup.controllers", "memory.max", "memory.current", "memory.stat"},
		usage: "memory.current",
		anon:  "anon",
	}
}

// ownCgroup returns the cgroup version that the text of /proc/self/cgroup decides, and the path of the process there.
// A line of the memory controller means cgroup v1 even beside a 0:: line, which the hybrid layout has too.
// Version 0 means that neither line is there.
func ownCgroup(text string) (version int, path string) {
	for line := range strings.SplitSeq(text, "\n") {
		// The path is the rest of the line: a cgroup name may contain a colon.
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 {
			continue
		}
		if hasName(f[1], "memory") {
			return 1, f[2]
		}
		if f[0] == "0" && f[1] == "" {
			version, path = 2, f[2]
		}
	}

	return version, path
}

// hasName reports whether name is one whole entry of a comma-separated list,
// so that memory_recursiveprot is not taken for memory.
func hasName(list, name string) bool {
	return slices.Contains(strings.Split(list, ","), name)
}

// components splits a cgroup path, a root field or a mount point.
// It refuses one that is not absolute or has a . or .. component:
// the kernel writes .. for what lies outside the root of a cgroup namespace.
func components(path string) ([]string, error) {
	if path == "/" {
		return nil, nil
	}
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return nil, fmt.Errorf("path %q is not absolute", path)
	}
	parts := strings.Split(rest, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return nil, fmt.Errorf("path %q has the component %q", path, p)
		}
	}

	return parts, nil
}

// parseMountinfo returns every entry of the text of /proc/self/mountinfo, of any filesystem type.
func parseMountinfo(text string) []mount {
	var mounts []mount
	for line := range strings.SplitSeq(text, "\n") {
		// The number of fields before the separator varies with the propagation of the mount.
		before, after, ok := strings.Cut(line, " - ")
		f, g := strings.Fields(before), strings.Fields(after)
		if !ok || len(f) < 6 || len(g) < 2 {
			continue
		}
		id, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		mounts = append(mounts, mount{
			id: id, root: unescape(f[3]), point: unescape(f[4]), fstype: g[0], options: g[len(g)-1],
		})
	}

	return mounts
}

// unescape decodes the octal escapes mountinfo uses for a space, a tab, a newline and a backslash.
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

// locate applies the first three steps of the design's resolution to the text of the two files:
// which version, the path, and the mounts whose root field is the path or a prefix of it by whole components.
// A path given as override stands in for the one of the process.
func locate(cgroupText, mountinfo, override string) (located, error) {
	version, path := ownCgroup(cgroupText)
	if version == 0 {
		return located{}, errors.New("/proc/self/cgroup has no line of the memory controller and no 0:: line")
	}
	if override != "" {
		path = override
	}
	want, err := components(path)
	if err != nil {
		return located{}, err
	}

	loc := located{version: version, path: path}
	for _, m := range parseMountinfo(mountinfo) {
		if version == 1 && (m.fstype != "cgroup" || !hasName(m.options, "memory")) {
			continue
		}
		if version == 2 && m.fstype != "cgroup2" {
			continue
		}
		root, err := components(m.root)
		if _, perr := components(m.point); err != nil || perr != nil {
			continue
		}
		if len(root) > len(want) || !slices.Equal(root, want[:len(root)]) {
			continue
		}
		loc.cands = append(loc.cands, candidate{mount: m, rest: want[len(root):]})
	}

	return loc, nil
}

// parseMountID returns the mount ID in the text of /proc/self/fdinfo/<fd>.
func parseMountID(fdinfo string) (int, error) {
	for line := range strings.SplitSeq(fdinfo, "\n") {
		v, ok := strings.CutPrefix(line, "mnt_id:")
		if !ok {
			continue
		}
		id, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("mnt_id: %w", err)
		}

		return id, nil
	}

	return 0, errors.New("no mnt_id line")
}

// statLine returns the line of the text of memory.stat that holds key,
// and the first line of the text when there is none, as in a file that only poses as memory.stat.
// An empty key asks for the first line.
func statLine(text, key string) string {
	first, _, _ := strings.Cut(text, "\n")
	if key == "" {
		return first
	}
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, key+" ") {
			return line
		}
	}

	return first
}

// number returns the value of a file that holds one number, and with a key the value of that key in memory.stat.
func number(text, key string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(statLine(text, key), key)), 10, 64)
}

// level returns the cgroup path of the level that lies i directories below the mount point of c.
func (c candidate) level(i int) string {
	if c.root == "/" {
		return "/" + strings.Join(c.rest[:i], "/")
	}

	return strings.Join(append([]string{c.root}, c.rest[:i]...), "/")
}

// directory returns the path of the directory of the process's own level, as c shows it.
func (c candidate) directory() string {
	return strings.Join(append([]string{strings.TrimSuffix(c.point, "/")}, c.rest...), "/")
}

func (m mount) describe() string {
	return fmt.Sprintf("mount %d at %s: root %s, type %s, options %s", m.id, m.point, m.root, m.fstype, m.options)
}
