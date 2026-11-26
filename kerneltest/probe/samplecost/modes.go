package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

// holder prints what each way of reaching the files of one level reads.
type holder struct {
	lv    level
	dir   string
	names []string
	key   string
	want  int
}

// timed takes the samples of one of the four ways of reading and prints what one of them cost.
func timed(r *resolution, opt options) error {
	levels := r.read()
	var ru0, ru1 syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru0)
	c0 := calls
	start := time.Now()
	for range opt.samples {
		if err := sample(r, levels, opt); err != nil {
			return err
		}
	}
	wall := time.Since(start)
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru1)
	if opt.samples == 0 {
		return nil
	}

	n := opt.samples
	cpu := time.Duration(ru1.Utime.Nano() + ru1.Stime.Nano() - ru0.Utime.Nano() - ru0.Stime.Nano())
	per := func(after, before int) float64 { return float64(after-before) / float64(n) }
	total := calls.openat + calls.read + calls.pread + calls.close - c0.openat - c0.read - c0.pread - c0.close
	fmt.Printf("mode=%s levels=%d of %d files=%d mountinfo_lines=%d samples=%d wall=%v/sample cpu=%v/sample"+
		" openat=%g read=%g pread64=%g close=%g calls=%g\n",
		opt.mode, len(levels), len(r.levels), len(r.names), r.lines, n, wall/time.Duration(n), cpu/time.Duration(n),
		per(calls.openat, c0.openat), per(calls.read, c0.read), per(calls.pread, c0.pread), per(calls.close, c0.close),
		per(total, 0))

	return nil
}

// sample makes the reads of one sample.
// Every way reads /proc/self/cgroup and /proc/meminfo by path, as a sampler has to.
func sample(r *resolution, levels []level, opt options) error {
	text, err := readPath("/proc/self/cgroup")
	if err != nil {
		return err
	}
	var cgroupText string
	if opt.mode == "resolve" {
		cgroupText = string(text)
	}
	if _, err := readPath("/proc/meminfo"); err != nil {
		return err
	}

	switch opt.mode {
	case "kept":
		for _, lv := range levels {
			for _, fd := range lv.files {
				if _, err := slurp(fd, true); err != nil {
					return err
				}
			}
		}

		return nil
	case "resolve":
		again, err := resolve(cgroupText, opt)
		if err != nil {
			return err
		}
		defer closeLevels(again.levels)
		for _, lv := range again.levels {
			for _, fd := range lv.files {
				if _, err := slurp(fd, false); err != nil {
					return err
				}
			}
		}

		return nil
	default:
		return reopen(r, levels, opt.mode == "reopen-check")
	}
}

// reopen opens every file of every level relative to the kept directory, reads it and closes it.
// With check it also asks which mount each opened file is on.
func reopen(r *resolution, levels []level, check bool) error {
	for _, lv := range levels {
		for _, name := range r.names {
			fd, err := openat(lv.dir, name, fileFlags)
			if err != nil {
				return err
			}
			if check {
				var id int
				if id, err = mountID(fd); err == nil && id != r.mount.id {
					err = fmt.Errorf("file %s of %s is on mount %d, not on %d", name, lv.cgroup, id, r.mount.id)
				}
			}
			if err == nil {
				_, err = slurp(fd, false)
			}
			closeFD(fd)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// gauge reads a number through fd from offset 0:
// a file that holds one number, or with a key the value of that key in memory.stat.
func gauge(fd int, key string) (int64, error) {
	b, err := slurp(fd, true)
	if err != nil {
		return 0, err
	}

	return number(string(b), key)
}

// grow writes to mib MiB of new memory.
// It prints what the kept descriptors of the usage file and of memory.stat read before and after the write,
// beside what descriptors opened after it read.
// A kept descriptor that did not follow at least half of the write is reported as STALE and makes the error.
// The memory is returned because it has to stay allocated while later readings are taken.
func grow(r *resolution, mib int) ([]byte, error) {
	lv, set := r.leaf(), filesOf(r.version)
	gauges := []struct{ name, key string }{{set.usage, ""}, {"memory.stat", set.anon}}
	kept, before := make([]int, len(gauges)), make([]int64, len(gauges))
	for i, g := range gauges {
		at := slices.Index(r.names, g.name)
		if at < 0 || lv.files == nil {
			return nil, fmt.Errorf("the process's own level was not read through %s", g.name)
		}
		kept[i] = lv.files[at]
		var err error
		if before[i], err = gauge(kept[i], g.key); err != nil {
			return nil, fmt.Errorf("%s: %w", g.name, err)
		}
	}

	block := make([]byte, mib<<20)
	for i := 0; i < len(block); i += 4096 {
		block[i] = 1
	}

	stale := false
	for i, g := range gauges {
		after, err := gauge(kept[i], g.key)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", g.name, err)
		}
		fd, err := openat(lv.dir, g.name, fileFlags)
		if err != nil {
			return nil, err
		}
		anew, err := gauge(fd, g.key)
		closeFD(fd)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", g.name, err)
		}

		verdict := "FRESH"
		if after-before[i] < int64(mib)<<19 {
			verdict, stale = "STALE", true
		}
		fmt.Printf("%s %s: the kept descriptor read %d MiB before and %d MiB after %d MiB were written;"+
			" a new descriptor reads %d MiB\n",
			verdict, strings.TrimSpace(g.name+" "+g.key), before[i]>>20, after>>20, mib, anew>>20)
	}
	if stale {
		return block, errors.New("a kept descriptor did not follow the write")
	}

	return block, nil
}

// mountIDs prints the mount ID the kernel gives for every directory and file of the levels,
// beside the ID of the mountinfo entry the level was reached through.
// It walks every candidate and does not stop at a mismatch, so one run shows all of them.
func mountIDs(cgroupText string, opt options) error {
	info, err := readPath("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	loc, err := locate(cgroupText, string(info), opt.path)
	if err != nil {
		return err
	}
	describe(loc)

	names := opt.names(loc.version)
	matched, failed := 0, 0
	compare := func(kind, name string, got, want int) {
		verdict := "MATCH"
		if got == want {
			matched++
		} else {
			verdict = "MISMATCH"
			failed++
		}
		fmt.Printf("%s %s %s fdinfo mnt_id=%d mountinfo ID=%d\n", verdict, kind, name, got, want)
	}
	for _, c := range loc.cands {
		if opt.mount != "" && c.point != opt.mount {
			continue
		}
		fmt.Println(c.describe())
		levels, err := walk(c, names, opt.deepest)
		for _, lv := range levels {
			compare("dir", lv.cgroup, lv.dirID, c.id)
			for i, id := range lv.fileIDs {
				compare("file", lv.cgroup+" "+names[i], id, c.id)
			}
			if lv.absent != "" {
				fmt.Printf("ABSENT file %s %s\n", lv.cgroup, lv.absent)
			}
		}
		closeLevels(levels)
		if err != nil {
			failed++
			fmt.Printf("UNREADABLE %v\n", err)
		}
	}

	fmt.Printf("mountid: %d matched, %d mismatched or unreadable\n", matched, failed)
	if failed > 0 {
		return fmt.Errorf("%d mount IDs mismatched or unreadable", failed)
	}
	if matched == 0 {
		return fmt.Errorf("no cgroup v%d memory mount shows %s", loc.version, loc.path)
	}

	return nil
}

// hold keeps the descriptors of the process's own level open and answers every line of standard input:
// the line alloc with what grow prints, any other line with a reading that carries the line as its label.
// Each answer ends with a line "done" and the input line, so the script that drives it knows when to go on.
func hold(r *resolution, opt options) error {
	h := holder{lv: r.leaf(), dir: r.mount.directory(), names: r.names, key: filesOf(r.version).anon, want: r.mount.id}
	if h.lv.files == nil {
		return errors.New("the process's own level has no memory files to hold")
	}

	var blocks [][]byte
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		if in.Text() == "alloc" {
			// A descriptor that did not follow is a finding, and the readings after it are still wanted.
			block, err := grow(r, opt.write)
			if err != nil {
				fmt.Println("ERROR", err)
			}
			blocks = append(blocks, block)
		} else {
			h.read(in.Text())
		}
		fmt.Println("done", in.Text())
	}
	runtime.KeepAlive(blocks)

	return in.Err()
}

// read prints one line for the directory and each file of the level, by each way of reaching it.
// A way that fails is printed with its error, because that is a result too.
func (h holder) read(label string) {
	h.show(label, ".", "kept-dir", h.lv.dir, false)
	h.open(label, ".", "open-by-path", atCWD, h.dir, dirFlags)
	for i, name := range h.names {
		h.show(label, name, "kept-fd", h.lv.files[i], true)
		h.open(label, name, "openat-kept-dir", h.lv.dir, name, fileFlags)
		h.open(label, name, "open-by-path", atCWD, h.dir+"/"+name, fileFlags)
	}
}

func (h holder) open(label, name, how string, dir int, path string, flags int) {
	fd, err := openat(dir, path, flags)
	if err != nil {
		fmt.Printf("READ %s %s %s error=%v\n", label, name, how, err)

		return
	}
	h.show(label, name, how, fd, flags == fileFlags)
	closeFD(fd)
}

// show prints the mount an open descriptor is on, whether that is the mount the level was resolved on,
// and for a file the line it reads from offset 0 with pread.
func (h holder) show(label, name, how string, fd int, isFile bool) {
	id, err := mountID(fd)
	if err != nil {
		fmt.Printf("READ %s %s %s error=%v\n", label, name, how, err)

		return
	}
	mount := "same"
	if id != h.want {
		mount = "OTHER"
	}
	line := fmt.Sprintf("READ %s %s %s mnt_id=%d mount=%s", label, name, how, id, mount)
	if isFile {
		b, err := slurp(fd, true)
		if err != nil {
			fmt.Printf("%s error=%v\n", line, err)

			return
		}
		key := ""
		if name == "memory.stat" {
			key = h.key
		}
		line += " value=" + statLine(string(b), key)
	}
	fmt.Println(line)
}
