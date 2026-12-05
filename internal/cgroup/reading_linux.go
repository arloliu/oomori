package cgroup

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
)

// errNewController is returned when a cgroup v2 level that had no memory files when it was resolved has them:
// a limit on it applies now, so the levels have to be resolved again.
var errNewController = errors.New("the memory controller was enabled after the level was resolved")

// ErrNotMember is returned on cgroup v1 when tasks of the process's own level does not list the process's main thread,
// whose cgroup is the one /proc/self/cgroup names.
// A cgroup renamed away, a new one made under its name and the process moved into it leave the path the same,
// and what was kept then names the old cgroup.
var ErrNotMember = errors.New("the process is not in the cgroup its level was resolved to")

// Read reads the limit, the usage and the inactive file pages of every visible level that has memory files.
//
// Each file is opened anew, relative to the directory the resolution verified and kept, never through a symbolic link.
// The mount of a file is checked when the levels are resolved, not here.
//
// A cgroup v2 level that had no memory files is looked at again,
// since a controller enabled later brings the files and a limit with it.
//
// Returns:
//   - []Reading: one for each level that has memory files, the process's own first when it is among them
//   - error: a file that is missing, unreadable or not understood, a key that memory.stat lacks,
//     a level whose memory controller was enabled after it was resolved,
//     an amount above 2^60 bytes that is not a "no limit" value,
//     ErrNoHierarchy for cgroup v1 with memory.use_hierarchy of 0 at a visible level,
//     or ErrNotMember for cgroup v1 when the process's own level no longer holds the process;
//     a failed read is never taken as "no limit"
func (r *Resolution) Read() ([]Reading, error) {
	readings := make([]Reading, 0, len(r.Levels))
	for _, lv := range r.Levels {
		if lv.bare {
			if err := lv.stillBare(); err != nil {
				return nil, fmt.Errorf("level %s: %w", lv.Path, err)
			}
		}
		if lv.root {
			if err := lv.stillRoot(); err != nil {
				return nil, fmt.Errorf("level %s: %w", lv.Path, err)
			}
		}
		if !lv.Memory {
			continue
		}
		rd, err := lv.read(r.Version)
		if err != nil {
			return nil, fmt.Errorf("level %s: %w", lv.Path, err)
		}
		readings = append(readings, rd)
	}
	// After the reads: a process still in its cgroup then was in it while they were made.
	// The root is not asked: the real root cannot be renamed, and its tasks lists every thread in it;
	// a process moved out of the root of its cgroup namespace sees a path with .., which no resolution accepts.
	if r.Version == 1 && r.Path != "/" && len(r.Levels) > 0 && r.Levels[0].Path == r.Path {
		if err := r.Levels[0].member(); err != nil {
			return nil, fmt.Errorf("level %s: %w", r.Path, err)
		}
	}

	return readings, nil
}

// member returns ErrNotMember when tasks of the level does not list the main thread, whose ID is the process ID.
// cgroup.procs would not do: it lists a process while any of its threads is in the cgroup.
func (lv *Level) member() error {
	f, err := lv.open("tasks")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	in, err := ParseTasks(f, os.Getpid())
	if err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	if !in {
		return ErrNotMember
	}

	return nil
}

// stillBare returns errNewController when cgroup.controllers of the level lists memory.
//
// shortcut: this read allocates, where the other reads of a sample do not;
// parse it in place if a process with levels that lack the controller is found to sample often.
func (lv *Level) stillBare() error {
	f, err := lv.open("cgroup.controllers")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	controllers, err := ParseControllers(f)
	if err != nil {
		return fmt.Errorf("cgroup.controllers: %w", err)
	}
	if slices.Contains(controllers, "memory") {
		return errNewController
	}

	return nil
}

// stillRoot returns errNewController when the level taken for the real root has a memory.max.
// The open is expected to fail at every sample, so its error is not wrapped: wrapping would allocate.
func (lv *Level) stillRoot() error {
	for {
		fd, err := syscall.Openat(int(lv.dir.Fd()), "memory.max", fileFlags, 0)
		switch {
		case err == nil:
			_ = syscall.Close(fd)

			return errNewController
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.ENOENT):
			return nil
		default:
			return fmt.Errorf("open memory.max: %w", err)
		}
	}
}

// read reads one level that has memory files.
func (lv *Level) read(version int) (Reading, error) {
	rd := Reading{Path: lv.Path}
	names := [3]string{"memory.max", "memory.current", "memory.stat"}
	if version == 1 {
		names = [3]string{"memory.limit_in_bytes", "memory.usage_in_bytes", "memory.stat"}
	}

	limit, err := lv.open(names[0])
	if err != nil {
		return Reading{}, err
	}
	defer func() { _ = limit.Close() }()
	usage, err := lv.open(names[1])
	if err != nil {
		return Reading{}, err
	}
	defer func() { _ = usage.Close() }()
	stat, err := lv.open(names[2])
	if err != nil {
		return Reading{}, err
	}
	defer func() { _ = stat.Close() }()

	if rd.Usage, err = ParseNumber(usage); err != nil {
		return Reading{}, fmt.Errorf("%s: %w", names[1], err)
	}
	if version == 1 {
		if err := lv.hierarchical(); err != nil {
			return Reading{}, err
		}
		own, err := ParseNumber(limit)
		if err != nil {
			return Reading{}, fmt.Errorf("%s: %w", names[0], err)
		}
		values, err := ParseStat(stat, "total_inactive_file", "hierarchical_memory_limit")
		if err != nil {
			return Reading{}, err
		}
		rd.InactiveFile = values[0]
		if rd.Limit, rd.Limited, err = limitV1(own, values[1]); err != nil {
			return Reading{}, err
		}
	} else {
		var unlimited bool
		if rd.Limit, unlimited, err = ParseMax(limit); err != nil {
			return Reading{}, fmt.Errorf("%s: %w", names[0], err)
		}
		rd.Limited = !unlimited
		values, err := ParseStat(stat, "inactive_file")
		if err != nil {
			return Reading{}, err
		}
		rd.InactiveFile = values[0]
	}

	// The limit of cgroup v1 was checked when its two fields were combined.
	if err := CheckBytes("a limit", rd.Limit); err != nil {
		return Reading{}, err
	}
	if err := CheckBytes("a usage", rd.Usage); err != nil {
		return Reading{}, err
	}

	return rd, CheckBytes("the inactive file pages", rd.InactiveFile)
}

// hierarchical returns ErrNoHierarchy when memory.use_hierarchy of the level reads 0.
func (lv *Level) hierarchical() error {
	f, err := lv.open("memory.use_hierarchy")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	on, err := ParseUseHierarchy(f)
	if err != nil {
		return fmt.Errorf("memory.use_hierarchy: %w", err)
	}
	if !on {
		return ErrNoHierarchy
	}

	return nil
}

// open opens one file of the level, relative to its kept directory.
func (lv *Level) open(name string) (*os.File, error) {
	return openAt(int(lv.dir.Fd()), name, fileFlags)
}
