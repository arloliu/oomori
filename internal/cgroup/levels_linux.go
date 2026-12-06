package cgroup

import (
	"fmt"
	"strings"
)

// Levels reads the cgroup levels of a process for the sampler, by the rules of the design:
// the levels are resolved again only when nothing is installed, when /proc/self/cgroup changed,
// or when a read through what is installed failed; and a new resolution must not lose a level silently.
type Levels struct {
	src Source
	// installed is the resolution of the last published sample, and nil after a resolution dropped it.
	installed *Resolution
	// candidate is what the last read resolved, until commit or abort.
	candidate *Resolution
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

var _ LevelReader = (*Levels)(nil)

// NewLevels returns a reader of the levels that src shows; nothing is read before its first Read.
func NewLevels(src Source) *Levels {
	return &Levels{src: src}
}

// ProcessLevels returns the reader of the levels of the running process.
func ProcessLevels() LevelReader {
	return NewLevels(Proc)
}

// ReadProcess reads the levels of the running process once and keeps nothing open.
func ReadProcess() ([]Reading, error) {
	return ReadOnce(Proc)
}

// ReadOnce resolves the levels that src shows, reads them and closes what it opened.
//
// Returns:
//   - []Reading: the readings of the visible levels that have memory files, the lowest first
//   - error: a cgroup that cannot be resolved, or a file that cannot be read or understood
func ReadOnce(src Source) ([]Reading, error) {
	res, err := Resolve(src)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Close() }()

	return res.Read()
}

// Read implements LevelReader.
func (c *Levels) Read() ([]Reading, bool, error) {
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
		c.Abort()

		return nil, false, err
	}

	return readings, len(res.Levels) > 0, nil
}

// Commit implements LevelReader.
func (c *Levels) Commit() {
	// Without a candidate the sample read through what is installed, whose baseline is already there.
	if c.candidate == nil {
		return
	}
	c.installed, c.candidate = c.candidate, nil
	b := &baseline{version: c.installed.Version, path: c.installed.Path}
	for _, lv := range c.installed.Levels {
		b.levels = append(b.levels, lv.Path)
	}
	c.baseline = b
}

// Abort implements LevelReader.
func (c *Levels) Abort() {
	if c.candidate != nil {
		_ = c.candidate.Close()
		c.candidate = nil
	}
}

// Close implements LevelReader.
func (c *Levels) Close() error {
	var err error
	if c.installed != nil {
		err = c.installed.Close()
		c.installed = nil
	}
	c.Abort()

	return err
}

func (c *Levels) procCgroup() (ProcCgroup, error) {
	f, err := c.src.ProcCgroup()
	if err != nil {
		return ProcCgroup{}, err
	}
	defer func() { _ = f.Close() }()

	return ParseProcCgroup(f)
}

// resolve drops every kept descriptor first, then resolves the levels and keeps the result aside.
func (c *Levels) resolve() (*Resolution, error) {
	if c.installed != nil {
		_ = c.installed.Close()
		c.installed = nil
	}
	c.Abort()
	res, err := Resolve(c.src)
	if err != nil {
		return nil, err
	}
	c.candidate = res

	return res, nil
}

// lost returns an error when the new resolution res hides a level the last successful sample saw.
// A level is the same level whichever mount shows it.
func (c *Levels) lost(res *Resolution) error {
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
				return fmt.Errorf("%w: level %s is no longer visible", ErrLostLevel, p)
			}
		}
	}
	if (res.Version != b.version || res.Path != b.path) && !visible[res.Path] {
		return fmt.Errorf("%w: the process moved to %s, whose own level is not visible", ErrLostLevel, res.Path)
	}

	return nil
}

// onPath reports whether the cgroup level is the cgroup path itself or one above it.
func onPath(level, path string) bool {
	return level == "/" || level == path || strings.HasPrefix(path, level+"/")
}
