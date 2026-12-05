// Command oom runs a workload that allocates memory, with or without oomori's guard,
// for the out-of-memory experiments of plan 004.
// A script outside it puts it in a cgroup with a limit and reads the kill counter;
// a run that is killed prints what it did up to its last progress line.
//
// Workloads:
//
//	burst      -workers goroutines each allocate a buffer of -size bytes or less, write every page, hold it -hold, and drop it;
//	           with -keep, that share of the allocated buffers is kept for the whole run instead;
//	           with -live, that many bytes are kept beside them for the whole run, as in steady;
//	           with -quiet-for, nothing is asked for that long from -quiet-at on
//	steady     -live bytes kept live for the whole run, and -workers goroutines that allocate buffers and drop them at once
//	unwritten  one reservation of -size bytes allocated, left unwritten and released; a sample later a second one;
//	           then both buffers written. With -write-first the first is written before its release, as a control
//	grow       no guard: -size bytes more every 20 ms, never dropped, printing the cgroup's memory.pressure every 100 ms
//	frag       -live bytes kept in pieces of -size bytes beside as many dropped, then one request of -request bytes;
//	           with -interleave the dropped pieces lie between the kept ones
//	queue      a queue of buffers of -size bytes that grows at -rate, asking by CanAllocate and reading the level;
//	           it sheds the oldest -shed-step of the queue on a refusal, and with -use-level when the level is not normal
//	shed       -live bytes kept and -shed bytes dropped, then Reclaim: how long it took and the room it reported
//	fill       -live bytes kept, a free heap of -shed bytes, and from -fill-at on -fill bytes written and kept at -rate;
//	           it asks nothing and prints the level of every sample that changes it
//	waiters    -live bytes kept as a list, and one caller that asks by Reserve for -size bytes, writes them and drops them, again and again
//
// With -spawn the probe runs itself once for each entry, all in its own cgroup, and prints each child's lines.
//
// Guards:
//
//	none     no guard: every request is allocated
//	enforce  TryReserve decides: a rejected request is not allocated, and the worker waits -backoff before its next one
//	query    CanAllocate decides and nothing is reserved; otherwise as enforce
//	idle     no guard, and no request is allocated: the worker waits -backoff, as a control for what a guard costs
//	shadow   TryReserve decides and is recorded, and the request is allocated either way;
//	         a rejection is false when no file of -hits counted a hit of its limit while its buffer was alive
//
// It writes only to standard output.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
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
	low                float64
	useLevel           bool
	shedStep           float64
	shed               int64
	shedKind           string
	spawn              string
	cpuWindow          time.Duration
	follow             bool
	followMargin       bool
	followAllowance    float64
	followBreaker      float64
	followCores        float64
	reclaimOnReject    bool
	trace              bool
	startAfter         time.Duration
	fill, fillPast     int64
	fillAt             time.Duration
	quietAt, quietFor  time.Duration
	quietDrop, calls   bool
	paceWaits          bool
}

func main() {
	var o options
	var hits string
	flag.StringVar(&o.workload, "workload", "burst", "burst or steady")
	flag.StringVar(&o.guard, "guard", "none", "none, enforce or shadow")
	flag.IntVar(&o.workers, "workers", 8, "goroutines that allocate")
	flag.Int64Var(&o.size, "size", 32<<20, "the largest buffer, in bytes; each is between half of it and all of it")
	flag.Int64Var(&o.live, "live", 0, "bytes kept live for the whole run in the steady and burst workloads")
	flag.BoolVar(&o.livePointers, "live-pointers", false, "keep -live as a list of 64-byte nodes the collector must walk")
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
	flag.DurationVar(&o.holdCache, "hold-cache", 0, "in the drop and shed workloads, how long everything is held before the drop")
	flag.BoolVar(&o.interleave, "interleave", false, "in the frag workload, drop every other piece instead of the second half; in the shed workload with oldest, make a node that stays live after each node of the queue")
	flag.StringVar(&o.gogc, "gogc", "", "set GOGC to this percentage, or off; empty leaves it")
	flag.Float64Var(&o.low, "low", -1, "the threshold of the level low, as a share of the total; below 0 leaves the default")
	flag.BoolVar(&o.useLevel, "use-level", false, "in the queue workload, shed a step and call Reclaim when the level is not normal")
	flag.Float64Var(&o.shedStep, "shed-step", 0.1, "in the queue workload, the share of the queue one step drops; 0 stops at the first refusal")
	flag.Int64Var(&o.shed, "shed", 0, "in the shed workload, the bytes dropped before Reclaim")
	flag.StringVar(&o.shedKind, "shed-kind", "bytes", "in the shed workload, what is dropped: bytes, small, small-interleaved, or oldest: the oldest -shed-step of a queue of -shed bytes of nodes")
	flag.StringVar(&o.spawn, "spawn", "", "run the probe once for each entry, separated by \";\", each a list of name=value flags")
	flag.DurationVar(&o.cpuWindow, "cpu-window", 0, "with -spawn, print the cgroup's processor time every this long; 0 never does")
	flag.BoolVar(&o.follow, "follow", false, "set GOMEMLIMIT at each interval to what the runtime holds plus the room of the cgroup, at most -gomemlimit")
	flag.BoolVar(&o.followMargin, "follow-margin", true, "with -follow, subtract the guard's margin from the limit")
	flag.Float64Var(&o.followAllowance, "follow-allowance", 0.1, "with -follow, the share of the live heap the limit stays above it")
	flag.Float64Var(&o.followBreaker, "follow-breaker", 0.25, "with -follow, the collector's share of -follow-cores over 5 s above which the fixed limit comes back for 5 s; 0 never")
	flag.Float64Var(&o.followCores, "follow-cores", 1, "with -follow, the processors the cgroup may use, which the breaker measures against")
	flag.BoolVar(&o.reclaimOnReject, "reclaim-on-reject", false, "after a rejection, call Reclaim, no sooner than it said")
	flag.BoolVar(&o.trace, "trace", false, "print a line at each admission and each return of Reclaim, with what the guard read")
	flag.Int64Var(&o.fill, "fill", 0, "in the fill workload, the bytes written and kept from -fill-at on; 0 writes none")
	flag.DurationVar(&o.fillAt, "fill-at", 0, "in the fill workload, when into the run the writing starts")
	flag.Int64Var(&o.fillPast, "fill-past", -1, "in the fill workload, stop writing once the budget is this many bytes under 0; below 0 never does")
	flag.DurationVar(&o.startAfter, "start-after", 0, "wait this long before anything else, and run that much shorter")
	flag.DurationVar(&o.quietAt, "quiet-at", 0, "in the burst and waiters workloads, when into the run nothing more is asked for")
	flag.DurationVar(&o.quietFor, "quiet-for", 0, "in the burst and waiters workloads, how long nothing is asked for from -quiet-at on; 0 never")
	flag.BoolVar(&o.paceWaits, "pace-waits", false, "under -rate, wait in sleeps of -backoff, as a worker refused under enforce does")
	flag.BoolVar(&o.quietDrop, "quiet-drop", false, "in the burst workload, at -quiet-at drop the list of -live-pointers and ask for -request by -wait")
	flag.BoolVar(&o.calls, "calls", false, "in the burst workload, print a line at each call of the guard to return memory")
	flag.StringVar(&hits, "hits", "", "comma-separated files that count hits of a limit: memory.events (its max line) or memory.failcnt; own names the process's own cgroup")
	flag.Parse()
	if hits != "" {
		o.hits = strings.Split(hits, ",")
	}

	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errKilled) {
			os.Exit(137)
		}
		os.Exit(1)
	}
}

func run(o options) error {
	if o.spawn != "" {
		return spawn(o)
	}
	if o.startAfter > 0 {
		time.Sleep(o.startAfter)
		o.duration -= o.startAfter
	}
	if err := setGOGC(o.gogc); err != nil {
		return err
	}
	if o.goRatio > 0 {
		setGoLimit(o.goRatio)
	}
	var g *oomori.Guard
	if o.guard != "none" && o.guard != "idle" {
		opts := []oomori.Option{oomori.WithInterval(o.interval)}
		if o.low >= 0 {
			opts = append(opts, oomori.WithLowLevel(o.low))
		}
		if !o.guardFree {
			opts = append(opts, oomori.WithoutFreeOSMemory())
		}
		if o.margin >= 0 {
			opts = append(opts, oomori.WithSafetyMargin(o.margin))
		}
		// From the environment and not a flag, so that the copies of -spawn get it as well.
		if v := ownGap(); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				return fmt.Errorf("%s: %w", ownGapEnv, err)
			}
			opts = append(opts, oomori.WithMaxFreeGap(d))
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
	fmt.Printf("START workload=%s guard=%s workers=%d size=%d live=%d hold=%v duration=%v margin=%v gomemlimit=%d gomaxprocs=%d\n",
		o.workload, o.guard, o.workers, o.size, o.live, o.hold, o.duration, o.margin, debug.SetMemoryLimit(-1), runtime.GOMAXPROCS(0))
	if o.follow {
		if g == nil || o.goRatio <= 0 {
			return errors.New("-follow needs a guard and -gomemlimit")
		}
		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() { w.follow(done) })
		defer func() {
			close(done)
			wg.Wait()
		}()
	}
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
