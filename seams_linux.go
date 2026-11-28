package oomori

import (
	"runtime/debug"

	"github.com/arloliu/oomori/internal/cgroup"
)

// platform returns the seams of Linux: the cgroup levels and /proc/meminfo of the running process.
func platform() seams {
	return seams{
		levels:  &cgroupLevels{src: cgroup.Proc},
		host:    procMeminfo,
		runtime: newRuntimeReader(),
		clock:   realClock{},
		freeOS:  debug.FreeOSMemory,

		freeRuntime: newRuntimeReader(),
		jitter:      newJitter(),
	}
}
