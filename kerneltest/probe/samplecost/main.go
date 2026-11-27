// Command samplecost measures, on a real kernel, how the files of the memory cgroup can be read.
//
// The modes reopen, reopen-check, kept and resolve time one sample under each way the design could read the files.
// The mode fresh shows whether a descriptor kept open returns a new value after the process wrote to new memory.
// The mode mountid compares the mount ID of every directory and file of the levels with the entry in mountinfo.
// The mode observe looks, at every interval, for a change to the cgroup mounts or to what the paths of the levels lead to.
// The mode hold keeps the descriptors of the process's own level and prints, for every line on standard input,
// what each way of reaching a file reads, so that a script can change the cgroup or place a mount in between.
//
// It is a measurement tool, not library code.
// It makes every system call of a sample through the wrappers in this file and counts them there,
// so the counts need no strace and can be taken in a container that has only this binary.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	dirFlags  = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	fileFlags = syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC

	// atCWD is AT_FDCWD, which package syscall does not export.
	atCWD = -100
)

// calls counts the system calls the probe makes to read files, by kind.
// Every open, read and close of the probe goes through the wrappers below, so nothing is left out.
var calls struct{ openat, read, pread, close int }

// buf is shared by every read: what a read returns is used or copied before the next one.
var buf = make([]byte, 1<<16)

type options struct {
	mode    string
	samples int
	mount   string
	files   []string
	path    string
	deepest int
	write   int

	interval time.Duration
	duration time.Duration
}

// level is one directory of a walk, with the mount ID of everything that was opened in it.
type level struct {
	cgroup string
	dir    int
	dirID  int
	// files holds a descriptor of every file of the level, and is nil for a level without memory files.
	files []int
	// fileIDs is kept for a level without memory files too, for the files it does have.
	fileIDs []int
	absent  string
}

// resolution is one pass of the design's resolution: the levels of the process as the first passing mount shows them.
type resolution struct {
	located

	names  []string
	mount  candidate
	lines  int
	levels []level
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "samplecost:", err)
		os.Exit(1)
	}
}

func run() error {
	opt, err := parseFlags()
	if err != nil {
		return err
	}
	text, err := readPath("/proc/self/cgroup")
	if err != nil {
		return err
	}
	if opt.mode == "mountid" {
		return mountIDs(string(text), opt)
	}

	r, err := resolve(string(text), opt)
	if err != nil {
		return err
	}
	r.describe()
	if len(r.read()) == 0 {
		return fmt.Errorf("no level under %s has the files %s", r.mount.point, strings.Join(r.names, " "))
	}

	switch opt.mode {
	case "fresh":
		_, err = grow(r, opt.write)

		return err
	case "hold":
		return hold(r, opt)
	case "observe":
		return observe(r, opt)
	default:
		return timed(r, opt)
	}
}

func parseFlags() (options, error) {
	var opt options
	modes := []string{"reopen", "reopen-check", "kept", "resolve", "fresh", "mountid", "hold", "observe"}
	flags := flag.NewFlagSet("samplecost", flag.ContinueOnError)
	flags.StringVar(&opt.mode, "mode", "reopen", strings.Join(modes, ", "))
	flags.IntVar(&opt.samples, "n", 1000, "samples of a timed mode")
	flags.StringVar(&opt.mount, "mount", "", "use only the cgroup mount at this mount point")
	names := flags.String("files", "", "comma-separated files of a level, in place of the design's list for the cgroup version")
	flags.StringVar(&opt.path, "path", "", "cgroup path to use in place of the one in /proc/self/cgroup")
	flags.IntVar(&opt.deepest, "levels", 0, "read the files of only this many of the deepest directories; 0 reads all")
	flags.IntVar(&opt.write, "write", 256, "MiB of new memory that fresh, and hold on the line alloc, write to")
	flags.DurationVar(&opt.interval, "interval", 100*time.Millisecond, "how often observe looks")
	flags.DurationVar(&opt.duration, "duration", time.Hour, "how long observe runs")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return opt, err
	}

	if *names != "" {
		opt.files = strings.Split(*names, ",")
	}
	if !slices.Contains(modes, opt.mode) {
		return opt, fmt.Errorf("unknown mode %q", opt.mode)
	}

	return opt, nil
}

func openat(dir int, name string, flags int) (int, error) {
	calls.openat++
	fd, err := syscall.Openat(dir, name, flags, 0)
	if err != nil {
		return -1, fmt.Errorf("open %s: %w", name, err)
	}

	return fd, nil
}

func closeFD(fd int) {
	calls.close++
	_ = syscall.Close(fd)
}

// slurp reads fd to its end: with pread from offset 0, leaving the file position alone, and with read from that position.
func slurp(fd int, pread bool) ([]byte, error) {
	n := 0
	for {
		if n == len(buf) {
			buf = append(buf, make([]byte, len(buf))...)
		}
		var m int
		var err error
		if pread {
			calls.pread++
			m, err = syscall.Pread(fd, buf[n:], int64(n))
		} else {
			calls.read++
			m, err = syscall.Read(fd, buf[n:])
		}
		if err != nil {
			return nil, err
		}
		if m == 0 {
			return buf[:n], nil
		}
		n += m
	}
}

func readPath(path string) ([]byte, error) {
	fd, err := openat(atCWD, path, fileFlags)
	if err != nil {
		return nil, err
	}
	b, err := slurp(fd, false)
	closeFD(fd)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return b, nil
}

// mountID asks the kernel which mount an open descriptor is on.
func mountID(fd int) (int, error) {
	b, err := readPath("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return 0, err
	}

	return parseMountID(string(b))
}

// walk opens the mount point of c and every directory below it down to the process's own level,
// each relative to the one before and never through a symbolic link, and opens the files of each level the same way.
// It records the mount ID of everything it opens and judges none: the caller compares them.
// The levels it returns hold open descriptors even when it fails.
func walk(c candidate, names []string, deepest int) ([]level, error) {
	levels := make([]level, 0, len(c.rest)+1)
	dir := atCWD
	for i, name := range append([]string{c.point}, c.rest...) {
		fd, err := openat(dir, name, dirFlags)
		if err != nil {
			return levels, err
		}
		dir = fd
		id, err := mountID(fd)
		if err != nil {
			closeFD(fd)

			return levels, fmt.Errorf("mount ID of directory %s: %w", c.level(i), err)
		}
		levels = append(levels, level{cgroup: c.level(i), dir: fd, dirID: id})
		if deepest > 0 && len(c.rest)-i >= deepest {
			continue
		}
		if err := levels[i].open(names); err != nil {
			return levels, err
		}
	}

	return levels, nil
}

func closeLevels(levels []level) {
	for _, lv := range levels {
		for _, fd := range lv.files {
			closeFD(fd)
		}
		closeFD(lv.dir)
	}
}

// offMount returns an error for the first directory or file that is not on the mount with the ID want.
func offMount(levels []level, names []string, want int) error {
	for _, lv := range levels {
		if lv.dirID != want {
			return fmt.Errorf("directory %s is on mount %d, not on %d", lv.cgroup, lv.dirID, want)
		}
		for i, id := range lv.fileIDs {
			if id != want {
				return fmt.Errorf("file %s of %s is on mount %d, not on %d", names[i], lv.cgroup, id, want)
			}
		}
	}

	return nil
}

// resolve reads mountinfo, walks the first candidate on which every directory and file is on the candidate's own mount,
// and then reads mountinfo again: the candidate's entry must be there unchanged, or the mounts moved during the walk.
func resolve(cgroupText string, opt options) (*resolution, error) {
	first, err := readPath("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	mountinfo := string(first)
	loc, err := locate(cgroupText, mountinfo, opt.path)
	if err != nil {
		return nil, err
	}

	names := opt.names(loc.version)
	err = fmt.Errorf("no cgroup v%d memory mount shows %s", loc.version, loc.path)
	for _, c := range loc.cands {
		if opt.mount != "" && c.point != opt.mount {
			continue
		}
		levels, werr := walk(c, names, opt.deepest)
		if werr == nil {
			werr = offMount(levels, names, c.id)
		}
		if werr != nil {
			closeLevels(levels)
			err = werr

			continue
		}

		second, err := readPath("/proc/self/mountinfo")
		if err == nil && !slices.Contains(parseMountinfo(string(second)), c.mount) {
			err = fmt.Errorf("the entry of mount %d changed in mountinfo during the walk", c.id)
		}
		if err != nil {
			closeLevels(levels)

			return nil, err
		}

		lines := strings.Count(mountinfo, "\n")

		return &resolution{located: loc, names: names, mount: c, lines: lines, levels: levels}, nil
	}

	return nil, err
}

func describe(loc located) {
	which := "the 0:: line"
	if loc.version == 1 {
		which = "the line of the memory controller"
	}
	fmt.Printf("cgroup v%d by %s of /proc/self/cgroup, path %s\n", loc.version, which, loc.path)
}

func (o options) names(version int) []string {
	if o.files != nil {
		return o.files
	}

	return filesOf(version).all
}

// open opens the files of the level and records the mount each is on.
// A file that does not exist makes it a level without memory files, which is not an error:
// the real root of cgroup v2 is one, and so is a level without the memory controller.
func (lv *level) open(names []string) error {
	for _, name := range names {
		fd, err := openat(lv.dir, name, fileFlags)
		if errors.Is(err, syscall.ENOENT) {
			lv.absent = name

			break
		}
		if err != nil {
			return err
		}
		lv.files = append(lv.files, fd)
		id, err := mountID(fd)
		if err != nil {
			return fmt.Errorf("mount ID of file %s of %s: %w", name, lv.cgroup, err)
		}
		lv.fileIDs = append(lv.fileIDs, id)
	}
	if lv.absent != "" {
		for _, fd := range lv.files {
			closeFD(fd)
		}
		lv.files = nil
	}

	return nil
}

// read returns the levels that have memory files.
func (r *resolution) read() []level {
	var read []level
	for _, lv := range r.levels {
		if lv.files != nil {
			read = append(read, lv)
		}
	}

	return read
}

// leaf returns the process's own level.
func (r *resolution) leaf() level {
	return r.levels[len(r.levels)-1]
}

func (r *resolution) describe() {
	describe(r.located)
	fmt.Println(r.mount.describe())
	fmt.Printf("mountinfo has %d lines\n", r.lines)
	for _, lv := range r.levels {
		switch {
		case lv.files != nil:
			fmt.Printf("level %s: read %s\n", lv.cgroup, strings.Join(r.names, " "))
		case lv.absent != "":
			fmt.Printf("level %s: no memory files, %s does not exist\n", lv.cgroup, lv.absent)
		default:
			fmt.Printf("level %s: left out by -levels\n", lv.cgroup)
		}
	}
}
