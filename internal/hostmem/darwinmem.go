package hostmem

import (
	"encoding/binary"
	"fmt"

	"github.com/arloliu/oomori/internal/cgroup"
)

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

// fromDarwin returns the physical memory of the machine and how much of it is available:
// the free pages, the file-backed ones, which hold the speculative ones, and the purgeable ones.
// No name was found for the count of inactive pages, so this is not the free and inactive pages of vm_stat.
func fromDarwin(m darwinMemory) (total, available uint64, err error) {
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

	return amounts(total, pages*pageSize)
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
