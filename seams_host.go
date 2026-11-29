//go:build windows || darwin

package oomori

import "runtime/debug"

// platform returns the seams of a platform with a host reader and no cgroups.
func platform() seams {
	return seams{host: hostMemory, runtime: newRuntimeReader(), clock: realClock{}, freeOS: debug.FreeOSMemory,
		freeRuntime: newRuntimeReader(), jitter: newJitter()}
}
