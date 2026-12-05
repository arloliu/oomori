package hostmem

import "unsafe"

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

// fromMemoryStatus returns the physical memory of the machine and how much of it is available.
func fromMemoryStatus(s memoryStatusEx) (total, available uint64, err error) {
	return amounts(s.totalPhys, s.availPhys)
}
