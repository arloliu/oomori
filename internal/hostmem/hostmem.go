// Package hostmem reads the memory of the machine on each system that has a reader.
//
// What calls the system is in one file for each system, read_linux.go, read_windows.go and read_darwin.go.
// What decodes the answer has no build tag, so that it is tested wherever the tests run.
package hostmem

import "github.com/arloliu/oomori/internal/cgroup"

// Reader returns the memory of the machine and how much of it is available, in bytes.
// The available amount it returns is never more than the total.
type Reader func() (total, available uint64, err error)

// amounts checks the memory of the machine as a platform reported it, in bytes:
// each amount is at most 2^60 bytes, and the available amount is never more than the total.
func amounts(total, available uint64) (uint64, uint64, error) {
	if err := cgroup.CheckBytes("the memory of the machine", total); err != nil {
		return 0, 0, err
	}
	if err := cgroup.CheckBytes("the available memory of the machine", available); err != nil {
		return 0, 0, err
	}

	return total, min(available, total), nil
}
