package cgroup

import "errors"

// ErrLostLevel is returned for a resolution that would lose a term the last successful sample had.
var ErrLostLevel = errors.New("a cgroup level of the last successful sample is lost")

// LevelReader reads the cgroup levels for one sample.
// Only the sampler calls it, and never two calls at once.
type LevelReader interface {
	// Read returns the readings of the visible levels that have memory files,
	// and whether any level is visible.
	// A new resolution it made is kept aside until Commit or Abort.
	Read() ([]Reading, bool, error)
	// Commit installs what the last Read resolved, once its sample was published.
	Commit()
	// Abort drops what the last Read resolved, when its sample was not published.
	Abort()
	// Close drops everything that is kept.
	Close() error
}
