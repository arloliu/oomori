//go:build !linux

package oomori

import "runtime/debug"

// platform returns the seams of a platform without support: no host reader, so the guard runs in the unsupported mode.
func platform() seams {
	return seams{runtime: newRuntimeReader(), clock: realClock{}, freeOS: debug.FreeOSMemory}
}
