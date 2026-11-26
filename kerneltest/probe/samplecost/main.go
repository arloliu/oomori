// Command samplecost measures what one sample of the cgroup files costs,
// under each way the design could read them.
//
// It is a measurement tool, not library code: cgroup v2 only,
// and the levels are joined from /proc/self/cgroup to the mount point given by -mount.
// Run it under `strace -c` with -n 0 and with -n N;
// the difference divided by N is the number of system calls of one sample.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const dirFlags = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
const fileFlags = syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC

var buf = make([]byte, 1<<16)

func check(err error, what string) {
	if err != nil {
		fmt.Fprintln(os.Stderr, what+":", err)
		os.Exit(1)
	}
}

// readAll reads fd to the end and returns the first chunk.
func readAll(fd int) []byte {
	n, err := syscall.Read(fd, buf)
	check(err, "read")
	for m := n; m > 0; {
		var tail [4096]byte
		m, err = syscall.Read(fd, tail[:])
		check(err, "read")
	}
	return buf[:n]
}

// preadAll reads fd from offset 0 to the end without moving it.
func preadAll(fd int) []byte {
	n, err := syscall.Pread(fd, buf, 0)
	check(err, "pread")
	off := int64(n)
	for m := n; m > 0; off += int64(m) {
		var tail [4096]byte
		m, err = syscall.Pread(fd, tail[:], off)
		check(err, "pread")
	}
	return buf[:n]
}

func readPath(path string) []byte {
	fd, err := syscall.Open(path, fileFlags, 0)
	check(err, path)
	b := readAll(fd)
	syscall.Close(fd)
	return b
}

// mountID returns the mnt_id line of /proc/self/fdinfo/<fd>.
func mountID(fd int) int {
	b := readPath("/proc/self/fdinfo/" + strconv.Itoa(fd))
	_, rest, ok := bytes.Cut(b, []byte("mnt_id:"))
	if !ok {
		check(fmt.Errorf("no mnt_id"), "fdinfo")
	}
	line, _, _ := bytes.Cut(rest, []byte("\n"))
	id, err := strconv.Atoi(string(bytes.TrimSpace(line)))
	check(err, "mnt_id")
	return id
}

func openat(dir int, name string, flags int) (int, error) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return -1, err
	}
	fd, _, e := syscall.Syscall6(syscall.SYS_OPENAT, uintptr(dir), uintptr(unsafe.Pointer(p)), uintptr(flags), 0, 0, 0)
	if e != 0 {
		return -1, e
	}
	return int(fd), nil
}

// walk opens the mount point and every component below it, checking the mount of each.
// It returns the descriptor of every level, the root first.
func walk(mount string, components []string, wantID int) []int {
	fd, err := syscall.Open(mount, dirFlags, 0)
	check(err, mount)
	dirs := []int{fd}
	for _, c := range components {
		if id := mountID(fd); id != wantID {
			check(fmt.Errorf("mount %d, want %d", id, wantID), c)
		}
		fd, err = openat(fd, c, dirFlags)
		check(err, c)
		dirs = append(dirs, fd)
	}
	if id := mountID(fd); id != wantID {
		check(fmt.Errorf("mount %d, want %d", id, wantID), "leaf")
	}
	return dirs
}

func main() {
	mode := flag.String("mode", "reopen", "reopen, reopen-check, kept, resolve or fresh")
	n := flag.Int("n", 1000, "samples")
	mount := flag.String("mount", "/sys/fs/cgroup", "cgroup v2 mount point")
	names := flag.String("files", "memory.max,memory.current,memory.stat", "files of a level")
	override := flag.String("path", "", "cgroup path to use in place of the one in /proc/self/cgroup")
	deepest := flag.Int("levels", 0, "read only this many of the deepest levels; 0 reads all")
	flag.Parse()
	files := strings.Split(*names, ",")

	path := *override
	for l := range strings.SplitSeq(string(readPath("/proc/self/cgroup")), "\n") {
		if p, ok := strings.CutPrefix(l, "0::"); ok && path == "" {
			path = p
		}
	}
	var components []string
	if path != "/" {
		components = strings.Split(strings.TrimPrefix(path, "/"), "/")
	}
	wantID := -1
	lines := strings.Split(string(readPath("/proc/self/mountinfo")), "\n")
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) > 4 && f[4] == *mount && strings.Contains(l, " - cgroup2 ") {
			wantID, _ = strconv.Atoi(f[0])
		}
	}
	if wantID < 0 {
		check(fmt.Errorf("no cgroup2 mount at %s", *mount), "mountinfo")
	}

	// The levels that have memory files, and a kept descriptor of each file.
	var levels []int
	var kept [][]int
	for _, d := range walk(*mount, components, wantID) {
		var fds []int
		for _, f := range files {
			fd, err := openat(d, f, fileFlags)
			if err != nil {
				break
			}
			fds = append(fds, fd)
		}
		if len(fds) == len(files) {
			levels = append(levels, d)
			kept = append(kept, fds)
		}
	}

	if len(levels) == 0 {
		check(fmt.Errorf("no level under %s has %s", *mount, *names), "levels")
	}
	if *deepest > 0 && *deepest < len(levels) {
		levels, kept = levels[len(levels)-*deepest:], kept[len(kept)-*deepest:]
	}

	if *mode == "fresh" {
		last := kept[len(kept)-1]
		num := func(b []byte) int64 {
			v, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
			return v
		}
		before := num(preadAll(last[1]))
		block := make([]byte, 256<<20)
		for i := 0; i < len(block); i += 4096 {
			block[i] = 1
		}
		after := num(preadAll(last[1]))
		fd, err := openat(levels[len(levels)-1], files[1], fileFlags)
		check(err, files[1])
		reopened := num(readAll(fd))
		fmt.Printf("kept descriptor: %d MiB before, %d MiB after writing 256 MiB; a new descriptor reads %d MiB\n",
			before>>20, after>>20, reopened>>20)
		_ = block[0]
		return
	}

	var ru0, ru1 syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru0)
	start := time.Now()
	for i := 0; i < *n; i++ {
		readPath("/proc/self/cgroup")
		readPath("/proc/meminfo")
		switch *mode {
		case "reopen", "reopen-check":
			for _, d := range levels {
				for _, f := range files {
					fd, err := openat(d, f, fileFlags)
					check(err, f)
					if *mode == "reopen-check" && mountID(fd) != wantID {
						check(fmt.Errorf("file off its mount"), f)
					}
					readAll(fd)
					syscall.Close(fd)
				}
			}
		case "kept":
			for _, fds := range kept {
				for _, fd := range fds {
					preadAll(fd)
				}
			}
		case "resolve":
			readPath("/proc/self/mountinfo")
			dirs := walk(*mount, components, wantID)
			for i, d := range dirs {
				for _, f := range files {
					if len(dirs)-i > len(levels) {
						break
					}
					fd, err := openat(d, f, fileFlags)
					if err != nil {
						break
					}
					mountID(fd)
					readAll(fd)
					syscall.Close(fd)
				}
				syscall.Close(d)
			}
			readPath("/proc/self/mountinfo")
		default:
			check(fmt.Errorf("unknown mode %q", *mode), "mode")
		}
	}
	wall := time.Since(start)
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru1)
	cpu := time.Duration(ru1.Utime.Nano()+ru1.Stime.Nano()) - time.Duration(ru0.Utime.Nano()+ru0.Stime.Nano())
	if *n > 0 {
		fmt.Printf("mode=%s levels=%d of %d files=%d mountinfo_lines=%d samples=%d wall=%v/sample cpu=%v/sample\n",
			*mode, len(levels), len(components)+1, len(files), len(lines)-1, *n,
			wall/time.Duration(*n), cpu/time.Duration(*n))
	}
}
