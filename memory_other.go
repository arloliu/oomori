//go:build !linux && !windows && !darwin

package oomori

import "errors"

// TotalMemory returns the most memory the process can use, in bytes.
// This platform is not supported, and it returns errors.ErrUnsupported.
func TotalMemory() (uint64, error) {
	return 0, errors.ErrUnsupported
}

// AvailableMemory returns how much memory is left to the process now, in bytes.
// This platform is not supported, and it returns errors.ErrUnsupported.
func AvailableMemory() (uint64, error) {
	return 0, errors.ErrUnsupported
}
