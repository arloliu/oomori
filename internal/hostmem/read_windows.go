package hostmem

import (
	"fmt"
	"syscall"
	"unsafe"
)

// kernel32.dll is one of the known DLLs of Windows, which the loader takes from the system directory only.
var globalMemoryStatusEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// read is the Reader of Windows: GlobalMemoryStatusEx. It has never been run.
func read() (total, available uint64, err error) {
	s := newMemoryStatusEx()
	//nolint:gosec // the call fills the struct the pointer names, whose length it was given
	if ok, _, callErr := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return 0, 0, fmt.Errorf("GlobalMemoryStatusEx: %w", callErr)
	}

	return fromMemoryStatus(s)
}

// Default returns the reader of this system.
func Default() Reader {
	return read
}
