package oomori

import (
	"encoding/binary"
	"fmt"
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

// darwinMemory is what sysctl of macOS reports about the memory of the machine,
// each value as syscall.Sysctl returns it.
// It is defined on every platform so that its decoding is tested where the tests run.
type darwinMemory struct {
	// memsize is hw.memsize, the physical memory in bytes, and pageSize is vm.pagesize.
	memsize, pageSize string
	// free, external and purgeable are vm.page_free_count, vm.page_pageable_external_count
	// and vm.page_purgeable_count, in pages.
	free, external, purgeable string
}

// hostFromDarwin returns the physical memory of the machine and how much of it is available:
// the free pages, the file-backed ones, which hold the speculative ones, and the purgeable ones.
// No name was found for the count of inactive pages, so this is not the free and inactive pages of vm_stat.
func hostFromDarwin(m darwinMemory) (total, available uint64, err error) {
	if total, err = sysctlNumber(m.memsize); err != nil {
		return 0, 0, fmt.Errorf("hw.memsize: %w", err)
	}
	pageSize, err := sysctlNumber(m.pageSize)
	if err != nil {
		return 0, 0, fmt.Errorf("vm.pagesize: %w", err)
	}
	var pages uint64
	for _, raw := range []string{m.free, m.external, m.purgeable} {
		n, err := sysctlNumber(raw)
		if err != nil {
			return 0, 0, fmt.Errorf("a count of pages: %w", err)
		}
		// A count above 2^60 is no count of pages, and three of them do not overflow.
		if err := cgroup.CheckBytes("a count of pages", n); err != nil {
			return 0, 0, err
		}
		pages += n
	}
	if pageSize == 0 || pages > cgroup.MaxBytes/pageSize {
		return 0, 0, fmt.Errorf("%d pages of %d bytes are not an amount of memory", pages, pageSize)
	}

	return hostAmounts(total, pages*pageSize)
}

// sysctlNumber decodes an integer of at most 64 bits as syscall.Sysctl returns it on macOS:
// its bytes, the least significant first, less a last byte of 0, which that function takes for the end of a string.
// The bytes left out are 0, so the width of the value does not matter.
func sysctlNumber(raw string) (uint64, error) {
	var b [8]byte
	if len(raw) > len(b) {
		return 0, fmt.Errorf("a value of %d bytes is not an integer", len(raw))
	}
	copy(b[:], raw)

	return binary.LittleEndian.Uint64(b[:]), nil
}
