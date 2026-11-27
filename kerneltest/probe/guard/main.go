// Command guard runs oomori's guard in the calling process and measures it from outside, through its public API.
//
// Modes:
//
//	idle      the guard alone for -duration: the processor time of the process per sample and per second
//	control   no guard, -tickers goroutines that only wake every interval: the same measure, for comparison
//	degraded  the guard under a load of reservations and busy goroutines for -duration: how many samples failed, and why
//	burst     reservations of -size in -workers goroutines: how far the Go runtime moves between two samples,
//	          beyond what was reserved, and how far a synchronous metrics.Read is from the last sample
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
	mode := flag.String("mode", "", "idle, control, degraded or burst")
	interval := flag.Duration("interval", 100*time.Millisecond, "the sampling interval of the guard")
	duration := flag.Duration("duration", 10*time.Second, "how long to run")
	workers := flag.Int("workers", 8, "goroutines that reserve and allocate")
	tickers := flag.Int("tickers", 2, "goroutines that only wake every interval, in the control mode")
	spinners := flag.Int("spinners", 0, "goroutines that only keep a processor busy, in the degraded mode")
	size := flag.Int64("size", 16<<20, "bytes of one reservation in the burst mode")
	hold := flag.Duration("hold", 10*time.Millisecond, "how long a filled buffer is kept in the burst mode")
	free := flag.Bool("free", false, "turn on WithFreeOSMemory in the burst mode")
	limit := flag.Uint64("limit", 2<<30, "the bound and GOMEMLIMIT of the burst mode, in bytes; 0 sets neither")
	flag.Parse()

	var err error
	switch *mode {
	case "idle":
		err = idle(*interval, *duration)
	case "control":
		err = control(*interval, *duration, *tickers)
	case "degraded":
		err = degraded(*interval, *duration, *workers, *spinners)
	case "burst":
		err = burst(*interval, *duration, *workers, *size, *hold, *limit, *free)
	default:
		err = fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
