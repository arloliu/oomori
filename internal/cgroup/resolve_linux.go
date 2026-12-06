package cgroup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// The flags of every open of a resolution: never through a symbolic link.
// These are the flags the mount ID test was measured with, on Linux 5.4 and 6.8.
const (
	dirFlags  = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	fileFlags = syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC

	// atCWD is AT_FDCWD, which package syscall does not export.
	atCWD = -100
)

// What the check of one file of a level found.
const (
	fileOnMount = iota
	fileOffMount
	fileAbsent
)

// What the check of the files of a level found.
const (
	// levelMemory is a level with memory files.
	levelMemory = iota
	// levelBare is a cgroup v2 level whose cgroup.controllers does not list memory.
	levelBare
	// levelRoot is the real root of cgroup v2, which has the controller and no memory.max.
	levelRoot
	// levelElsewhere is a level with a file on another mount than its directory, which a bind mount over that one file causes:
	// this candidate does not supply the level.
	levelElsewhere
)

// Where each kept file of a level is in Level.files.
// A cgroup v2 level without the memory controller keeps cgroup.controllers alone, first.
const (
	keptLimit = iota
	keptUsage
	keptStat
	// keptHierarchy is memory.use_hierarchy, which cgroup v1 alone has.
	keptHierarchy

	keptControllers = 0
)

// Proc is the Source of the running process.
var Proc Source = procSource{}

// Source is what a resolution asks of the kernel besides opening directories and files:
// the text of two files of /proc, and the mount an open descriptor is on.
// Tests put a fixture behind it, which states the mount of each directory and file of a tree.
type Source interface {
	// ProcCgroup opens /proc/self/cgroup.
	ProcCgroup() (io.ReadCloser, error)
	// Mountinfo opens /proc/self/mountinfo.
	Mountinfo() (io.ReadCloser, error)
	// MountID returns the ID of the mount that the open directory or file is on.
	MountID(f *os.File) (int, error)
}

// Level is one cgroup on the path of the process that a mount shows:
// the cgroup of the process itself, or one above it.
type Level struct {
	// Path is the cgroup of the level, which is the same whichever mount shows it.
	Path string
	// Memory is false for a level that has no memory files and gives no reading:
	// a cgroup v2 level without the memory controller, and the real root of cgroup v2.
	Memory bool
	// Mount is the mount the level is read through.
	Mount Mount

	// dir is the directory of the level, verified to be on Mount and kept open.
	dir *os.File
	// files are the files the level is read through, by the kept constants:
	// each is the descriptor whose mount the resolution checked, kept open until the levels are resolved again.
	// A mount placed over the name of one later does not change what it reads,
	// and one of a cgroup that was removed fails its read, which resolves the levels again.
	files []kept
	// bare is true for a cgroup v2 level whose cgroup.controllers did not list memory when it was resolved.
	// The controller can be enabled later, so every read asks again.
	bare bool
	// root is true for a level taken for the real root of cgroup v2: it listed memory and had no memory.max.
	// The root of a cgroup namespace reads the same while its controller is switched off and on,
	// so every read looks for the file again.
	root bool
}

// Resolution is the outcome of resolving the cgroup of the process.
type Resolution struct {
	// Version is 1 or 2, and 0 when /proc/self/cgroup names no memory cgroup.
	Version int
	// Path is the cgroup of the process.
	Path string
	// Levels are the levels that are visible, the process's own first when it is among them.
	// It is empty when no mount shows any level, and then only the terms of the host apply.
	Levels []Level
}

// file is the descriptor of a file that a sample opens, reads to its end and closes.
// An os.File costs each such file a call to fcntl, two allocations and a finalizer,
// and a file of /proc a try at the poller; a sample opens eleven files for three levels.
//
// shortcut: as an io.Reader it allocates nothing only while the descriptor is under 256, the numbers the runtime keeps boxed,
// and 8 bytes for each file above that; keep a reader in the level if a process with that many open files is found to matter.
type file int

var _ io.ReadCloser = file(0)

// kept is a file of a level that stays open; see Level.files.
// It reads from off, which Level.rewound sets to the start of the file before each read to the end.
type kept struct {
	f   *os.File
	off int64
}

type procSource struct{}

var _ Source = procSource{}

// walked is one candidate mount and the directories of the levels it shows.
type walked struct {
	mount Mount
	// top is the number of path components of the mount's root field: the first level the mount can show.
	top int
	// dirs holds the directory of level top, then of each level below it, as far as the walk passed.
	dirs []*os.File
}

// Resolve finds the cgroup of the process and the directory each of its levels is read through.
//
// It trusts no path: it opens every directory relative to the one above it, never through a symbolic link,
// and asks the kernel which mount each open directory and file is on.
// A directory that is not on its candidate's mount, and one that does not exist or is not a directory,
// means the candidate does not show that level or any below it.
// A file of a level that is not on its directory's mount means the next candidate is tried for that level.
// Any other failure fails the resolution; it is never taken to mean that a level is not visible.
//
// The caller closes the Resolution.
//
// Returns:
//   - *Resolution: the version, the path and the visible levels; no level is not an error
//   - error: a file of /proc that cannot be read or parsed, a path with a . or .. component,
//     a mount ID that cannot be read, a mount that changed during the walk,
//     a level that is shown and that no mount supplies, or a file of a level that is missing
//     without being an expected absence
func Resolve(src Source) (*Resolution, error) {
	pc, err := readProcCgroup(src)
	if err != nil {
		return nil, err
	}
	if pc.Version == 0 {
		return &Resolution{}, nil
	}
	want, err := components(pc.Path)
	if err != nil {
		return nil, fmt.Errorf("cgroup of the process: %w", err)
	}
	first, err := readMountinfo(src)
	if err != nil {
		return nil, err
	}

	res := &Resolution{Version: pc.Version, Path: pc.Path}
	// Every directory of every walk stays open until the levels are chosen, and the open directory pins its mount:
	// an ID that was freed cannot be given to another mount in between.
	var opened []*os.File
	defer func() {
		for _, dir := range opened {
			if !slices.ContainsFunc(res.Levels, func(lv Level) bool { return lv.dir == dir }) {
				_ = dir.Close()
			}
		}
	}()

	walks := candidates(pc.Version, want, first)
	for i := range walks {
		if walks[i].dirs, err = walk(src, walks[i], want, &opened); err != nil {
			res.Levels = nil

			return nil, err
		}
	}

	// The entry of every candidate must still be there, unchanged.
	// Otherwise the mounts moved during the walk, and what an ID named in the first read is not known.
	// The options of cgroup v2 are left out: they belong to the one superblock of the machine,
	// and a mount of cgroup2 anywhere from the initial user namespace sets them, moving nothing.
	second, err := readMountinfo(src)
	if err != nil {
		return nil, err
	}
	for _, w := range walks {
		if !slices.ContainsFunc(second, func(m Mount) bool {
			if pc.Version == 2 {
				m.Options = w.mount.Options
			}

			return m == w.mount
		}) {
			return nil, fmt.Errorf("mount %d at %s changed in mountinfo during the walk", w.mount.ID, w.mount.Point)
		}
	}

	for k := len(want); k >= 0; k-- {
		// The process's own level below the root, which is the one Read asks for its tasks.
		lv, visible, err := supply(src, pc.Version, walks, k, k > 0 && k == len(want))
		if err != nil {
			// The levels below this one were supplied, and their files are open.
			_ = res.closeFiles()
			res.Levels = nil

			return nil, fmt.Errorf("level %s: %w", levelPath(want, k), err)
		}
		if visible {
			lv.Path = levelPath(want, k)
			res.Levels = append(res.Levels, lv)
		}
	}

	return res, nil
}

// OpenFile opens the file at path for one read, without the cost of an os.File; see file.
//
// Returns:
//   - io.ReadCloser: the open file; the caller closes it
//   - error: a failed open
func OpenFile(path string) (io.ReadCloser, error) {
	f, err := openRead(atCWD, path, syscall.O_RDONLY|syscall.O_CLOEXEC)
	if err != nil {
		return nil, err
	}

	return f, nil
}

func readProcCgroup(src Source) (ProcCgroup, error) {
	f, err := src.ProcCgroup()
	if err != nil {
		return ProcCgroup{}, err
	}
	defer func() { _ = f.Close() }()

	return ParseProcCgroup(f)
}

func readMountinfo(src Source) ([]Mount, error) {
	f, err := src.Mountinfo()
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	return ParseMountinfo(f)
}

// components splits a cgroup path, a root field or a mount point.
// It refuses one that is not absolute or has an empty, a . or a .. component:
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

// levelPath returns the cgroup of the level that is k components deep on the path of the process.
func levelPath(want []string, k int) string {
	return "/" + strings.Join(want[:k], "/")
}

// candidates returns the mounts of the needed kind whose root field is the path of the process
// or a prefix of it by whole components, in the order of mountinfo.
// An entry whose root field or mount point cannot be split is no candidate, and that is not an error:
// a container that also mounts the hierarchy of its host gets a root field with .. for that mount.
func candidates(version int, want []string, mounts []Mount) []walked {
	var walks []walked
	for _, m := range mounts {
		if version == 1 && (m.FSType != "cgroup" || !hasName([]byte(m.Options), "memory")) {
			continue
		}
		if version == 2 && m.FSType != "cgroup2" {
			continue
		}
		root, err := components(m.Root)
		if _, perr := components(m.Point); err != nil || perr != nil {
			continue
		}
		if len(root) > len(want) || !slices.Equal(root, want[:len(root)]) {
			continue
		}
		walks = append(walks, walked{mount: m, top: len(root)})
	}

	return walks
}

// walk opens the mount point of a candidate and then each directory down to the process's own level.
// It returns the directories that are on the candidate's mount, and stops at the first that is not.
// Everything it opens goes into opened, which the caller closes.
func walk(src Source, w walked, want []string, opened *[]*os.File) ([]*os.File, error) {
	var dirs []*os.File
	at, name := atCWD, w.mount.Point
	for k := w.top; ; k++ {
		dir, err := openAt(at, name, dirFlags)
		if isHidden(err) {
			return dirs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("level %s through mount %d: %w", levelPath(want, k), w.mount.ID, err)
		}
		*opened = append(*opened, dir)
		id, err := src.MountID(dir)
		if err != nil {
			return nil, fmt.Errorf("mount ID of level %s through mount %d: %w", levelPath(want, k), w.mount.ID, err)
		}
		if id != w.mount.ID {
			return dirs, nil
		}
		dirs = append(dirs, dir)
		if k == len(want) {
			return dirs, nil
		}
		at, name = int(dir.Fd()), want[k]
	}
}

// supply finds the first candidate that shows level k with every file of the level on the candidate's mount.
// The level is visible when some candidate shows it, and then one of them has to supply it.
// own is true for the process's own level below the root.
func supply(src Source, version int, walks []walked, k int, own bool) (lv Level, visible bool, err error) {
	for _, w := range walks {
		j := k - w.top
		if j < 0 || j >= len(w.dirs) {
			continue
		}
		visible = true
		// Only the mount point of a mount that shows the whole hierarchy can be the real root.
		kind, files, err := checkFiles(src, version, w.dirs[j], w.mount.ID, k == 0, own)
		if err != nil {
			return Level{}, true, fmt.Errorf("through mount %d: %w", w.mount.ID, err)
		}
		if kind != levelElsewhere {
			lv := Level{Memory: kind == levelMemory, Mount: w.mount, dir: w.dirs[j], files: files}
			lv.bare, lv.root = kind == levelBare, kind == levelRoot

			return lv, true, nil
		}
	}
	if visible {
		return Level{}, true, errors.New("a mount shows the level, and none shows all of its files on that mount")
	}

	return Level{}, false, nil
}

// checkFiles checks every file a level is read through: each has to be there and on the mount of dir.
// On cgroup v1 the process's own level below the root, own, is also read through tasks, which is checked and not kept.
//
// Returns:
//   - kind: levelMemory for a level with memory files, levelBare for a cgroup v2 level without the memory controller,
//     levelRoot for the real root of cgroup v2, and levelElsewhere when a file is on another mount
//   - files: the files of the level that stay open, as Level.files has them; the caller closes them
//   - error: a file that is missing without being an expected absence, or that cannot be opened or checked
func checkFiles(src Source, version int, dir *os.File, id int, root, own bool) (kind int, files []kept, err error) {
	if version == 1 {
		names := []string{"memory.limit_in_bytes", "memory.usage_in_bytes", "memory.stat", "memory.use_hierarchy"}
		if own {
			names = append(names, "tasks")
		}
		states, open, err := checkAll(src, dir, id, names)
		if err != nil || slices.Contains(states, fileOffMount) {
			closeAll(open)

			return levelElsewhere, nil, err
		}
		if i := slices.Index(states, fileAbsent); i >= 0 {
			closeAll(open)

			return 0, nil, fmt.Errorf("%s does not exist", names[i])
		}
		// tasks is opened anew at every sample; see Level.member.
		closeAll(open[keptHierarchy+1:])

		return levelMemory, keep(open[:keptHierarchy+1]), nil
	}

	f, state, err := checkFile(src, dir, id, "cgroup.controllers")
	if err != nil || state == fileOffMount {
		return levelElsewhere, nil, err
	}
	if state == fileAbsent {
		return 0, nil, errors.New("cgroup.controllers does not exist")
	}
	controllers, err := ParseControllers(f)
	if err != nil {
		_ = f.Close()

		return 0, nil, fmt.Errorf("cgroup.controllers: %w", err)
	}
	if !slices.Contains(controllers, "memory") {
		return levelBare, keep([]*os.File{f}), nil
	}
	_ = f.Close()

	names := []string{"memory.max", "memory.current", "memory.stat"}
	states, open, err := checkAll(src, dir, id, names)
	if err != nil || slices.Contains(states, fileOffMount) {
		closeAll(open)

		return levelElsewhere, nil, err
	}
	// The real root of the hierarchy has neither file; the root of a cgroup namespace has both.
	if root && states[0] == fileAbsent && states[1] == fileAbsent {
		closeAll(open)

		return levelRoot, nil, nil
	}
	if i := slices.Index(states, fileAbsent); i >= 0 {
		closeAll(open)

		return 0, nil, fmt.Errorf("%s does not exist", names[i])
	}

	return levelMemory, keep(open), nil
}

// checkAll checks each of the named files of dir.
//
// Returns:
//   - []int: what the check of each file found
//   - []*os.File: the files that are open, in the order of names, nil where a file is absent or on another mount;
//     the caller closes them, also when the error is not nil
//   - error: a file that cannot be opened or checked
func checkAll(src Source, dir *os.File, id int, names []string) ([]int, []*os.File, error) {
	states := make([]int, len(names))
	open := make([]*os.File, len(names))
	for i, name := range names {
		f, state, err := checkFile(src, dir, id, name)
		if err != nil {
			return nil, open, err
		}
		states[i], open[i] = state, f
	}

	return states, open, nil
}

// keep returns the checked files as the files a level keeps.
func keep(open []*os.File) []kept {
	files := make([]kept, len(open))
	for i, f := range open {
		files[i].f = f
	}

	return files
}

// closeAll closes the files that are open; a nil stands for one that is not.
func closeAll(open []*os.File) {
	for _, f := range open {
		if f != nil {
			_ = f.Close()
		}
	}
}

// checkFile opens one file of dir and asks which mount it is on.
// It returns the open file only when the file is on the mount with the given ID.
func checkFile(src Source, dir *os.File, id int, name string) (*os.File, int, error) {
	f, err := openAt(int(dir.Fd()), name, fileFlags)
	if errors.Is(err, syscall.ENOENT) {
		return nil, fileAbsent, nil
	}
	if err != nil {
		return nil, 0, err
	}
	got, err := src.MountID(f)
	if err != nil {
		_ = f.Close()

		return nil, 0, fmt.Errorf("mount ID of %s: %w", name, err)
	}
	if got != id {
		_ = f.Close()

		return nil, fileOffMount, nil
	}

	return f, fileOnMount, nil
}

// openAt opens name relative to the directory at, as a file that is kept or asked for its mount.
func openAt(at int, name string, flags int) (*os.File, error) {
	f, err := openRead(at, name, flags)
	if err != nil {
		return nil, err
	}

	return os.NewFile(uintptr(f), name), nil
}

// openRead opens name relative to the directory at, for one read.
func openRead(at int, name string, flags int) (file, error) {
	for {
		fd, err := syscall.Openat(at, name, flags, 0)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return -1, fmt.Errorf("open %s: %w", name, err)
		}

		return file(fd), nil
	}
}

// isHidden reports whether an open failed in a way that a covering mount explains:
// nothing is there, or what is there is not a directory, or it is a symbolic link.
// Such a directory is not shown through its candidate, and that is not an error.
func isHidden(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

// Close closes the directories and the files that are kept open for the levels.
func (r *Resolution) Close() error {
	err := r.closeFiles()
	for _, lv := range r.Levels {
		err = errors.Join(err, lv.dir.Close())
	}
	r.Levels = nil

	return err
}

// closeFiles closes the files that are kept open for the levels, and leaves their directories.
func (r *Resolution) closeFiles() error {
	var err error
	for i := range r.Levels {
		for _, k := range r.Levels[i].files {
			err = errors.Join(err, k.f.Close())
		}
		r.Levels[i].files = nil
	}

	return err
}

// Read implements io.Reader: it reads on from where the last read of the file ended.
func (k *kept) Read(p []byte) (int, error) {
	n, err := k.f.ReadAt(p, k.off)
	k.off += int64(n)

	return n, err
}

// Read implements io.Reader.
func (f file) Read(p []byte) (int, error) {
	for {
		n, err := syscall.Read(int(f), p)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if n == 0 && len(p) > 0 {
			return 0, io.EOF
		}

		return n, nil
	}
}

// Close implements io.Closer.
func (f file) Close() error {
	return syscall.Close(int(f))
}

// ProcCgroup opens /proc/self/cgroup.
func (procSource) ProcCgroup() (io.ReadCloser, error) {
	return OpenFile("/proc/self/cgroup")
}

// Mountinfo opens /proc/self/mountinfo.
func (procSource) Mountinfo() (io.ReadCloser, error) {
	return os.Open("/proc/self/mountinfo")
}

// MountID reads the mount ID of f from /proc/self/fdinfo.
func (procSource) MountID(f *os.File) (int, error) {
	info, err := os.Open("/proc/self/fdinfo/" + strconv.Itoa(int(f.Fd())))
	if err != nil {
		return 0, err
	}
	defer func() { _ = info.Close() }()

	return ParseMountID(info)
}
