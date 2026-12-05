package hostmem

import (
	"fmt"
	"syscall"
)

// read is the Reader of macOS: the size of physical memory and the counts of pages of its kernel,
// read by name through sysctl.
// syscall.SysctlUint32 is not used: vm.page_purgeable_count is wider than 32 bits and it fails on that.
func read() (total, available uint64, err error) {
	var m darwinMemory
	for _, v := range []struct {
		name string
		to   *string
	}{
		{"hw.memsize", &m.memsize},
		{"vm.pagesize", &m.pageSize},
		{"vm.page_free_count", &m.free},
		{"vm.page_pageable_external_count", &m.external},
		{"vm.page_purgeable_count", &m.purgeable},
	} {
		if *v.to, err = syscall.Sysctl(v.name); err != nil {
			return 0, 0, fmt.Errorf("sysctl %s: %w", v.name, err)
		}
	}

	return fromDarwin(m)
}

// Default returns the reader of this system.
func Default() Reader {
	return read
}
