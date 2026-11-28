// Command guard runs oomori's guard in the calling process and measures it from outside, through its public API.
//
// Modes:
//
//	idle      the guard alone for -duration: the processor time of the process per sample and per second;
//	          with -poll, also the oldest its last successful sample got and how often it was not healthy
//	control   no guard, -tickers goroutines that only wake every interval: the same measure, for comparison
//	degraded  the guard under a load of reservations and busy goroutines for -duration: how many samples failed, and why
//	burst     reservations of -size in -workers goroutines: how far the Go runtime moves between two samples,
//	          beyond what was reserved, and how far a synchronous metrics.Read is from the last sample
//	watch     the guard alone for -duration, printing its state, total, tightest term and levels when they change
//	free      debug.FreeOSMemory with a live heap of -live bytes in -shape, after -drop bytes of garbage, -calls times;
//	          with -offheap the bytes are held outside the Go heap instead, with -collected collected before they are dropped
//
// It writes only to standard output.
// The reports of 2026-11-27 ran it five cgroup levels deep, in a transient user scope with a memory limit:
//
//	systemd-run --user --scope -p MemoryMax=3G ./guard -mode burst -size 67108864 -workers 16
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

func main() {
	mode := flag.String("mode", "", "idle, control, degraded, burst, free or watch")
	interval := flag.Duration("interval", 100*time.Millisecond, "the sampling interval of the guard")
	duration := flag.Duration("duration", 10*time.Second, "how long to run")
	workers := flag.Int("workers", 8, "goroutines that reserve and allocate")
	tickers := flag.Int("tickers", 2, "goroutines that only wake every interval, in the control mode")
	spinners := flag.Int("spinners", 0, "goroutines that only keep a processor busy, in the degraded mode")
	size := flag.Int64("size", 16<<20, "bytes of one reservation in the burst mode")
	hold := flag.Duration("hold", 10*time.Millisecond, "how long a filled buffer is kept in the burst mode")
	free := flag.Bool("free", true, "let the guard return free memory to the system in the burst mode; false sets WithoutFreeOSMemory")
	limit := flag.Uint64("limit", 2<<30, "the bound and GOMEMLIMIT of the burst mode, in bytes; 0 sets neither")
	shape := flag.String("shape", "bytes", "the live heap of the free mode: bytes, buffers of 1 MiB, or pointers, nodes of 64 bytes")
	live := flag.Int64("live", 1<<30, "bytes of live heap in the free mode")
	drop := flag.Int64("drop", 1<<30, "bytes of garbage made before each call in the free mode")
	calls := flag.Int("calls", 3, "calls of debug.FreeOSMemory in the free mode")
	offheap := flag.Bool("offheap", false, "hold -drop bytes outside the Go heap in the free mode instead of dropping them")
	collected := flag.Bool("collected", false, "in the free mode, collect while the garbage is still held, then drop it")
	poll := flag.Duration("poll", 0, "in the idle mode, how often to read the guard's freshness; 0 never does")
	flag.Parse()

	var err error
	switch *mode {
	case "idle":
		err = idle(*interval, *duration, *poll)
	case "control":
		err = control(*interval, *duration, *tickers)
	case "degraded":
		err = degraded(*interval, *duration, *workers, *spinners)
	case "burst":
		err = burst(*interval, *duration, *workers, *size, *hold, *limit, *free)
	case "watch":
		err = watch(*interval, *duration)
	case "free":
		err = freeMode(*shape, *live, *drop, *calls, *offheap, *collected)
	default:
		err = fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
