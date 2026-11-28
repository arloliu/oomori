package oomori

import (
	"unsafe"

	"github.com/arloliu/oomori/internal/cgroup"
)

// hostAmounts checks the memory of the machine as a platform reported it, in bytes:
// each amount is at most 2^60 bytes, and the available amount is never more than the total.
func hostAmounts(total, available uint64) (uint64, uint64, error) {
	if err := cgroup.CheckBytes("the memory of the machine", total); err != nil {
		return 0, 0, err
	}
	if err := cgroup.CheckBytes("the available memory of the machine", available); err != nil {
		return 0, 0, err
	}

	return total, min(available, total), nil
}

// hostTerms takes the readings of a platform without cgroups: the bound, then the machine.
// The bound is validated before anything is read, so a bad value is an error on every host.
func hostTerms(host hostReader, limit string) (terms, error) {
	var t terms
	var err error
	if t.bound, err = envBound(limit); err != nil {
		return terms{}, err
	}
	if t.hostTotal, t.hostAvailable, err = host(); err != nil {
		return terms{}, err
	}

	return t, nil
}

// memoryStatusEx is MEMORYSTATUSEX of Windows, which GlobalMemoryStatusEx fills.
// It is defined on every platform so that its layout is tested where the tests run:
// two 32-bit fields, then seven 64-bit ones, 64 bytes in all.
type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

// newMemoryStatusEx returns the struct with its length set, as GlobalMemoryStatusEx requires.
func newMemoryStatusEx() memoryStatusEx {
	return memoryStatusEx{length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
}

// hostFromMemoryStatus returns the physical memory of the machine and how much of it is available.
func hostFromMemoryStatus(s memoryStatusEx) (total, available uint64, err error) {
	return hostAmounts(s.totalPhys, s.availPhys)
}
