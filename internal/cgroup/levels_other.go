//go:build !linux

package cgroup

// ProcessLevels returns a nil reader: this platform has no cgroups.
// It is a nil interface, which a caller compares with nil, and not a nil pointer inside one.
func ProcessLevels() LevelReader {
	return nil
}

// ReadProcess returns no reading: this platform has no cgroups.
func ReadProcess() ([]Reading, error) {
	return nil, nil
}
