// Package oomori tells a process how much memory it may use and how much of that is left.
//
// TotalMemory returns the most memory the process can use, and AvailableMemory how much is left now.
// On Linux both look at the memory of the machine and at every cgroup level the process can see,
// on cgroup v1 and v2: the cgroup of the process and each one above it.
// The level with the least room decides, which need not be the cgroup of the process itself.
// Page cache that can be dropped does not count as used.
//
// New creates a Guard on the same readings, which answers at run time whether an allocation is safe to make.
// A background goroutine samples the cgroup levels, the machine and the Go runtime.
// Available, CanAllocate and TryReserve answer from one atomic number, without a file read, a system call or a lock.
// A released amount comes back only on a sample that began after the release.
// Level says whether the budget is far from nothing, low or gone, so that a program sheds before a request is rejected;
// Reclaim asks for a collection after shedding, and reports the room once the runtime has returned the memory.
// The guard lowers the chance of an out-of-memory kill; it does not rule one out.
// Unlimited returns a guard that admits every request, for a program that must run on when New fails, and for tests.
//
// # A limit the process cannot see
//
// A container usually sees its own cgroup and none above it.
// On cgroup v2 a limit on a cgroup above it, such as the one a Kubernetes node keeps for all pods, is then not in the result,
// and the total is too high for a container that has no limit of its own.
// For that case the environment variable OOMORI_MEMORY_LIMIT supplies an upper bound:
// a whole number of bytes, optionally with a unit, such as 536870912, 512Mi or 512MiB.
// A unit with an i is a power of 1024 and one without is a power of 1000, without regard to case.
// The bound never raises a limit that was read.
// A value that is not a size from 1 to 2^60 bytes is an error from both functions; it is never ignored.
//
// The usage of the other cgroups under a level the process cannot see is not visible either,
// so the available amount can be optimistic even with a bound.
//
// # What is not counted
//
// memory.high is not counted as a limit, and swap is not counted as available.
// The limit of the Go runtime, GOMEMLIMIT, is not part of either number; a guard counts it.
//
// # Platforms
//
// On Linux both functions and the guard read the machine and the cgroup levels.
// On Windows and macOS they read the memory of the machine only, through GlobalMemoryStatusEx and gopsutil;
// that read has never been run on either.
// Elsewhere both functions return errors.ErrUnsupported, and a guard admits every request and reports StateUnsupported.
package oomori
