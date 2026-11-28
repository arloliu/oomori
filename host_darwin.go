package oomori

import (
	"fmt"

	"github.com/shirou/gopsutil/v4/mem"
)

// hostMemory is the hostReader of macOS: gopsutil's mem.VirtualMemory,
// the size of physical memory and its free and inactive pages. It has never been run.
func hostMemory() (total, available uint64, err error) {
	v, err := mem.VirtualMemory()
	if err != nil {
		return 0, 0, fmt.Errorf("virtual memory: %w", err)
	}

	return hostAmounts(v.Total, v.Available)
}
