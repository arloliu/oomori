package cgroup

import (
	"fmt"
	"os"
)

// Read reads the limit, the usage and the inactive file pages of every visible level that has memory files.
//
// Each file is opened anew, relative to the directory the resolution verified and kept, never through a symbolic link.
// The mount of a file is checked when the levels are resolved, not here.
//
// Returns:
//   - []Reading: one for each level that has memory files, the process's own first when it is among them
//   - error: a file that is missing, unreadable or not understood, a key that memory.stat lacks,
//     an amount above 2^60 bytes that is not a "no limit" value,
//     or ErrNoHierarchy for cgroup v1 with memory.use_hierarchy of 0 at a visible level;
//     a failed read is never taken as "no limit"
func (r *Resolution) Read() ([]Reading, error) {
	var readings []Reading
	for _, lv := range r.Levels {
		if !lv.Memory {
			continue
		}
		rd, err := lv.read(r.Version)
		if err != nil {
			return nil, fmt.Errorf("level %s: %w", lv.Path, err)
		}
		readings = append(readings, rd)
	}

	return readings, nil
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
