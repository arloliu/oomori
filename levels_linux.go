package oomori

import (
	"errors"
	"fmt"
	"strings"

	"github.com/arloliu/oomori/internal/cgroup"
)

// errLostLevel is returned for a resolution that would lose a term the last successful sample had.
var errLostLevel = errors.New("a cgroup level of the last successful sample is lost")

// cgroupLevels reads the cgroup levels of the process for the sampler, by the rules of the design:
// the levels are resolved again only when nothing is installed, when /proc/self/cgroup changed,
// or when a read through what is installed failed; and a new resolution must not lose a level silently.
type cgroupLevels struct {
	src cgroup.Source
	// installed is the resolution of the last published sample, and nil after a resolution dropped it.
	installed *cgroup.Resolution
	// candidate is what the last read resolved, until commit or abort.
	candidate *cgroup.Resolution
	// baseline is the last published sample, and nil before the first.
	baseline *baseline
}

// baseline is what a new resolution is judged against: the last successful sample.
type baseline struct {
	version int
	path    string
	// levels are the cgroup paths of every visible level, whether or not it gave a reading.
	levels []string
}

var _ levelReader = (*cgroupLevels)(nil)

func (c *cgroupLevels) read() ([]cgroup.Reading, bool, error) {
	pc, err := c.procCgroup()
	if err != nil {
		return nil, false, err
	}

	res, resolved := c.installed, false
	if res == nil || res.Version != pc.Version || res.Path != pc.Path {
		if res, err = c.resolve(); err != nil {
			return nil, false, err
		}
		resolved = true
	}
	readings, err := res.Read()
	if err != nil && !resolved {
		// Resolved at most once a sample, and then every reading starts over.
		if res, err = c.resolve(); err != nil {
			return nil, false, err
		}
		resolved = true
		readings, err = res.Read()
	}
	if err == nil && resolved {
		err = c.lost(res)
	}
	if err != nil {
		c.abort()

		return nil, false, err
	}

	return readings, len(res.Levels) > 0, nil
}

func (c *cgroupLevels) commit() {
	if c.candidate != nil {
		c.installed, c.candidate = c.candidate, nil
	}
	if c.installed == nil {
		return
	}
	b := &baseline{version: c.installed.Version, path: c.installed.Path}
	for _, lv := range c.installed.Levels {
		b.levels = append(b.levels, lv.Path)
	}
	c.baseline = b
}

func (c *cgroupLevels) abort() {
	if c.candidate != nil {
		_ = c.candidate.Close()
		c.candidate = nil
	}
}

func (c *cgroupLevels) close() error {
	var err error
	if c.installed != nil {
		err = c.installed.Close()
		c.installed = nil
	}
	c.abort()

	return err
}

func (c *cgroupLevels) procCgroup() (cgroup.ProcCgroup, error) {
	f, err := c.src.ProcCgroup()
	if err != nil {
		return cgroup.ProcCgroup{}, err
	}
	defer func() { _ = f.Close() }()

	return cgroup.ParseProcCgroup(f)
}

// resolve drops every kept descriptor first, then resolves the levels and keeps the result aside.
func (c *cgroupLevels) resolve() (*cgroup.Resolution, error) {
	if c.installed != nil {
		_ = c.installed.Close()
		c.installed = nil
	}
	c.abort()
	res, err := cgroup.Resolve(c.src)
	if err != nil {
		return nil, err
	}
	c.candidate = res

	return res, nil
}

// lost returns an error when the new resolution res hides a level the last successful sample saw.
// A level is the same level whichever mount shows it.
func (c *cgroupLevels) lost(res *cgroup.Resolution) error {
	b := c.baseline
	if b == nil {
		return nil
	}
	visible := make(map[string]bool, len(res.Levels))
	for _, lv := range res.Levels {
		visible[lv.Path] = true
	}
	if res.Version == b.version {
		for _, p := range b.levels {
			if onPath(p, res.Path) && !visible[p] {
				return fmt.Errorf("%w: level %s is no longer visible", errLostLevel, p)
			}
		}
	}
	if (res.Version != b.version || res.Path != b.path) && !visible[res.Path] {
		return fmt.Errorf("%w: the process moved to %s, whose own level is not visible", errLostLevel, res.Path)
	}

	return nil
}

// onPath reports whether the cgroup level is the cgroup path itself or one above it.
func onPath(level, path string) bool {
	return level == "/" || level == path || strings.HasPrefix(path, level+"/")
}
