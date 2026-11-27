package main

import (
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ident is what tells one open directory or file from another: the mount it is on, and its device and inode.
type ident struct {
	mnt int
	dev uint64
	ino uint64
}

func identOf(fd int) (ident, error) {
	mnt, err := mountID(fd)
	if err != nil {
		return ident{}, err
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return ident{}, fmt.Errorf("fstat: %w", err)
	}

	return ident{mnt: mnt, dev: st.Dev, ino: st.Ino}, nil
}

func (i ident) String() string {
	return fmt.Sprintf("mnt_id=%d dev=%d ino=%d", i.mnt, i.dev, i.ino)
}

// watched is one directory or file of the levels: its path, and what the descriptor kept from the start is.
type watched struct {
	path string
	kept ident
}

// underCgroup returns, sorted, the entries of the text of mountinfo
// whose mount point is a cgroup mount point or below one, of any filesystem type:
// a mount placed over a cgroup file or directory is one of them.
// points holds cgroup mount points seen earlier, so a cgroup mount that went away still counts its old place.
func underCgroup(text string, points []string) []string {
	points = append(slices.Clone(points), cgroupPoints(text)...)

	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		point := unescape(f[4])
		if slices.ContainsFunc(points, func(p string) bool {
			return point == p || strings.HasPrefix(point, strings.TrimSuffix(p, "/")+"/")
		}) {
			lines = append(lines, line)
		}
	}
	slices.Sort(lines)

	return lines
}

// cgroupPoints returns the mount points of the cgroup mounts in the text of mountinfo.
func cgroupPoints(text string) []string {
	var points []string
	for _, m := range parseMountinfo(text) {
		if m.fstype == "cgroup" || m.fstype == "cgroup2" {
			points = append(points, m.point)
		}
	}

	return points
}

// observe is the observer of the check of the mounts:
// at every interval it compares the entries of mountinfo at or below a cgroup mount point with those of the start,
// and opens every directory and file of the levels again by path to compare its mount, device and inode
// with those of the descriptor kept from the start.
// It prints a line whenever what it sees changes, a line every minute, and a summary at the end.
func observe(r *resolution, opt options) error {
	text, err := readPath("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	points := cgroupPoints(string(text))
	base := underCgroup(string(text), points)

	var items []watched
	for i, lv := range r.levels {
		dir := strings.Join(append([]string{strings.TrimSuffix(r.mount.point, "/")}, r.mount.rest[:i]...), "/")
		id, err := identOf(lv.dir)
		if err != nil {
			return fmt.Errorf("directory %s: %w", dir, err)
		}
		items = append(items, watched{path: dir, kept: id})
		for j, fd := range lv.files {
			id, err := identOf(fd)
			if err != nil {
				return fmt.Errorf("file %s/%s: %w", dir, r.names[j], err)
			}
			items = append(items, watched{path: dir + "/" + r.names[j], kept: id})
		}
	}
	// A script that places a mount over the level, from outside the process, finds its targets here.
	fmt.Println("POINT", r.mount.point)
	fmt.Println("LEAF", r.mount.directory())
	fmt.Printf("observing %d mountinfo entries and %d directories and files every %s for %s, from %s\n",
		len(base), len(items), opt.interval, opt.duration, time.Now().UTC().Format(time.RFC3339Nano))
	for _, line := range base {
		fmt.Println("BASE", line)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	tick := time.NewTicker(opt.interval)
	defer tick.Stop()
	minute := time.NewTicker(time.Minute)
	defer minute.Stop()
	end := time.After(opt.duration)

	start := time.Now()
	var prev []string
	var samples, differing, episodes, late int
	var widest time.Duration
	last := start
	report := func(what string) {
		fmt.Printf("%s t=%s samples=%d differing=%d episodes=%d late=%d widest-gap=%s\n",
			what, time.Since(start).Round(time.Millisecond), samples, differing, episodes, late, widest)
	}
	for {
		select {
		case <-stop:
			report("SUMMARY stopped")

			return nil
		case <-end:
			report("SUMMARY")

			return nil
		case <-minute.C:
			report("PROGRESS")
		case now := <-tick.C:
			gap := now.Sub(last)
			last = now
			widest = max(widest, gap)
			// A gap of two intervals or more is a stretch the observer did not look at.
			if gap >= 2*opt.interval {
				late++
				fmt.Printf("LATE t=%s gap=%s\n", now.Sub(start).Round(time.Millisecond), gap)
			}

			diff := look(base, points, items)
			samples++
			if len(diff) > 0 {
				differing++
			}
			if slices.Equal(diff, prev) {
				continue
			}
			t := time.Since(start).Round(time.Millisecond)
			if len(diff) == 0 {
				fmt.Printf("SAME t=%s\n", t)
			} else {
				if len(prev) == 0 {
					episodes++
				}
				fmt.Printf("DIFF t=%s\n", t)
				for _, d := range diff {
					fmt.Println("  ", d)
				}
			}
			prev = diff
		}
	}
}

// look returns every way in which what it sees now differs from the start, sorted; none means the same.
func look(base, points []string, items []watched) []string {
	var diff []string
	text, err := readPath("/proc/self/mountinfo")
	if err != nil {
		diff = append(diff, "mountinfo unreadable: "+err.Error())
	} else {
		now := underCgroup(string(text), points)
		for _, line := range base {
			if !slices.Contains(now, line) {
				diff = append(diff, "mountinfo gone: "+line)
			}
		}
		for _, line := range now {
			if !slices.Contains(base, line) {
				diff = append(diff, "mountinfo new: "+line)
			}
		}
	}

	for _, it := range items {
		fd, err := openat(atCWD, it.path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC)
		if err != nil {
			diff = append(diff, fmt.Sprintf("path %s: %v", it.path, err))

			continue
		}
		id, err := identOf(fd)
		closeFD(fd)
		if err != nil {
			diff = append(diff, fmt.Sprintf("path %s: %v", it.path, err))
		} else if id != it.kept {
			diff = append(diff, fmt.Sprintf("path %s: opened %s, kept %s", it.path, id, it.kept))
		}
	}
	slices.Sort(diff)

	return diff
}
