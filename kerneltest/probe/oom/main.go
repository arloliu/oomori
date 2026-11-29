// Command oom runs a workload that allocates memory, with or without oomori's guard,
// for the out-of-memory experiments of plan 004.
// A script outside it puts it in a cgroup with a limit and reads the kill counter;
// a run that is killed prints what it did up to its last progress line.
//
// Workloads:
//
//	burst      -workers goroutines each allocate a buffer of -size bytes or less, write every page, hold it -hold, and drop it;
//	           with -keep, that share of the allocated buffers is kept for the whole run instead
//	steady     -live bytes kept live for the whole run, and -workers goroutines that allocate buffers and drop them at once
//	unwritten  one reservation of -size bytes allocated, left unwritten and released; a sample later a second one;
//	           then both buffers written. With -write-first the first is written before its release, as a control
//	grow       no guard: -size bytes more every 20 ms, never dropped, printing the cgroup's memory.pressure every 100 ms
//	frag       -live bytes kept in pieces of -size bytes beside as many dropped, then one request of -request bytes;
//	           with -interleave the dropped pieces lie between the kept ones
//
// Guards:
//
//	none     no guard: every request is allocated
//	enforce  TryReserve decides: a rejected request is not allocated, and the worker waits -backoff before its next one
//	shadow   TryReserve decides and is recorded, and the request is allocated either way;
//	         a rejection is false when no file of -hits counted a hit of its limit while its buffer was alive
//
// It writes only to standard output.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/arloliu/oomori"
)

type options struct {
	workload, guard    string
	workers            int
	size, live         int64
	hold, backoff      time.Duration
	duration, interval time.Duration
	margin, goRatio    float64
	hits               []string
	freeEvery          time.Duration
	guardFree          bool
	cache              int64
	watch              bool
	writeFirst         bool
	laterRatio         float64
	rate               float64
	laterAt            time.Duration
	keep               float64
	gogc               string
	request            int64
	interleave         bool
	livePointers       bool
	wait               string
	holdCache          time.Duration
}

func main() {
	var o options
	var hits string
	flag.StringVar(&o.workload, "workload", "burst", "burst or steady")
	flag.StringVar(&o.guard, "guard", "none", "none, enforce or shadow")
	flag.IntVar(&o.workers, "workers", 8, "goroutines that allocate")
	flag.Int64Var(&o.size, "size", 32<<20, "the largest buffer, in bytes; each is between half of it and all of it")
	flag.Int64Var(&o.live, "live", 0, "bytes kept live for the whole run in the steady workload")
	flag.BoolVar(&o.livePointers, "live-pointers", false, "in the steady workload, keep -live as a list of 64-byte nodes the collector must walk")
	flag.DurationVar(&o.hold, "hold", 100*time.Millisecond, "how long a buffer of the burst workload is kept")
	flag.DurationVar(&o.backoff, "backoff", 10*time.Millisecond, "the wait after a rejection under enforce")
	flag.DurationVar(&o.duration, "duration", 5*time.Second, "how long to run")
	flag.DurationVar(&o.interval, "interval", 100*time.Millisecond, "the sampling interval of the guard")
	flag.Float64Var(&o.margin, "margin", -1, "the safety margin of the guard; below 0 leaves the default")
	flag.Float64Var(&o.goRatio, "gomemlimit", 0, "set GOMEMLIMIT to this share of oomori.TotalMemory, as memlimit does; 0 leaves it")
	flag.BoolVar(&o.guardFree, "guard-free", true, "let the guard return free memory to the system; false sets WithoutFreeOSMemory")
	flag.DurationVar(&o.freeEvery, "free-on-reject", 0, "after a rejection, call debug.FreeOSMemory at most once in this long; 0 never does")
	flag.Int64Var(&o.cache, "cache", 0, "before the workload, write a file of this many bytes and read it back, to fill the page cache")
	flag.BoolVar(&o.watch, "watch", false, "print the guard's total, with the time in milliseconds since the epoch, whenever it changes")
	flag.BoolVar(&o.writeFirst, "write-first", false, "in the unwritten workload, write the first buffer before releasing its reservation")
	flag.Float64Var(&o.rate, "rate", 0, "the most MiB a second the workers allocate together; 0 is as fast as they can")
	flag.Float64Var(&o.laterRatio, "gomemlimit-later", 0, "set GOMEMLIMIT to this share of oomori.TotalMemory at -later-at into the run; 0 never does")
	flag.DurationVar(&o.laterAt, "later-at", 2*time.Second, "when -gomemlimit-later takes effect")
	flag.Float64Var(&o.keep, "keep", 0, "the share of allocated buffers the burst workload keeps for the whole run, from 0 to 1")
	flag.Int64Var(&o.request, "request", 0, "the bytes of the one request of the frag workload")
	flag.StringVar(&o.wait, "wait", "try", "in the drop workload, ask by TryReserve every interval (try) or by one Reserve (reserve)")
	flag.DurationVar(&o.holdCache, "hold-cache", 0, "in the drop workload, how long the cache is held before it is dropped")
	flag.BoolVar(&o.interleave, "interleave", false, "in the frag workload, drop every other piece instead of the second half")
	flag.StringVar(&o.gogc, "gogc", "", "set GOGC to this percentage, or off; empty leaves it")
	flag.StringVar(&hits, "hits", "", "comma-separated files that count hits of a limit: memory.events (its max line) or memory.failcnt; own names the process's own cgroup")
	flag.Parse()
	if hits != "" {
		o.hits = strings.Split(hits, ",")
	}

	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(o options) error {
	if err := setGOGC(o.gogc); err != nil {
		return err
	}
	if o.goRatio > 0 {
		setGoLimit(o.goRatio)
	}
	var g oomori.Guard
	if o.guard != "none" {
		opts := []oomori.Option{oomori.WithInterval(o.interval)}
		if !o.guardFree {
			opts = append(opts, oomori.WithoutFreeOSMemory())
		}
		if o.margin >= 0 {
			opts = append(opts, oomori.WithSafetyMargin(o.margin))
		}
		var err error
		if g, err = oomori.New(opts...); err != nil {
			return err
		}
		defer g.Close()
	}
	w, err := newWorkload(o, g)
	if err != nil {
		return err
	}
	fmt.Printf("START workload=%s guard=%s workers=%d size=%d live=%d hold=%v duration=%v margin=%v gomemlimit=%d\n",
		o.workload, o.guard, o.workers, o.size, o.live, o.hold, o.duration, o.margin, debug.SetMemoryLimit(-1))
	if o.gogc != "" {
		fmt.Printf("GOGC %s keep=%v\n", o.gogc, o.keep)
	}

	return w.run()
}

// setGOGC sets the garbage collector's percentage from -gogc: a number, or off; empty leaves it.
func setGOGC(v string) error {
	switch v {
	case "":
		return nil
	case "off":
		debug.SetGCPercent(-1)

		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fmt.Errorf("-gogc %q is not a percentage or off", v)
	}
	debug.SetGCPercent(n)

	return nil
}
