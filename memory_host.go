//go:build windows || darwin

package oomori

import "os"

// TotalMemory returns the most memory the process can use, in bytes.
//
// It is the least of the memory of the machine and the upper bound in the environment variable OOMORI_MEMORY_LIMIT
// when that is set. A limit on the process, such as a job object or a container, is not read.
// The read of the machine has never been run on this platform.
//
// Returns:
//   - uint64: the total, in bytes
//   - error: the memory of the machine that cannot be read,
//     or a value of OOMORI_MEMORY_LIMIT that is not a size from 1 to 2^60 bytes
func TotalMemory() (uint64, error) {
	t, err := hostTerms(hostMemory, os.Getenv(envLimit))
	if err != nil {
		return 0, err
	}

	return t.total(), nil
}

// AvailableMemory returns how much memory is left to the process now, in bytes.
//
// It is the least room over the machine and the upper bound in OOMORI_MEMORY_LIMIT when that is set;
// against the bound, the used memory of the whole machine counts as the process's.
// The read of the machine has never been run on this platform.
//
// Returns:
//   - uint64: the available amount, in bytes, never more than TotalMemory returns from the same readings
//   - error: the errors of TotalMemory
func AvailableMemory() (uint64, error) {
	t, err := hostTerms(hostMemory, os.Getenv(envLimit))
	if err != nil {
		return 0, err
	}

	return t.rawAvailable(), nil
}
