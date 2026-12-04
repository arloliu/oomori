package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/arloliu/oomori"
)

// ownGapEnv names the variable a build of plan 017 reads the ceiling of the gap between the guard's own calls from.
// The probe only prints it: the builds that do not know it run today's rule.
const ownGapEnv = "OOMORI_EXP_OWN_GAP"

// quiet sleeps to the end of the quiet time of -quiet-at and -quiet-for when the run is inside it.
func (w *workload) quiet(start time.Time) {
	if w.o.quietFor <= 0 {
		return
	}
	since := time.Since(start)
	if end := w.o.quietAt + w.o.quietFor; since >= w.o.quietAt && since < end {
		time.Sleep(end - since)
	}
}

// watchCalls prints a line whenever the guard has made a call to return memory, polled every 20 ms, until done.
func (w *workload) watchCalls(start time.Time, done <-chan struct{}) {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	var last uint64
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		if s := w.g.Stats(); s.FreeCalls != last {
			last = s.FreeCalls
			fmt.Printf("CALL ms=%d n=%d helped=%d available=%d\n", time.Since(start).Milliseconds(), s.FreeCalls, s.FreeCallsHelped, s.Available)
		}
	}
}

// quietDrop waits for the quiet time, drops what drop drops and asks for -request, by -wait, for the quiet time at most.
// It prints how long after the drop the request was admitted, and the guard's calls before the drop and by then.
func (w *workload) quietDrop(start time.Time, drop func()) {
	time.Sleep(time.Until(start.Add(w.o.quietAt)))
	before := w.g.Stats().FreeCalls
	drop()
	asked := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), w.o.quietFor)
	defer cancel()
	r, err := w.ask(ctx)
	after := time.Since(asked)
	r.Release()
	fmt.Printf("QDROP wait=%s request=%d admitted=%t after_ms=%d calls_before=%d calls_after=%d\n",
		w.o.wait, w.o.request, err == nil, after.Milliseconds(), before, w.g.Stats().FreeCalls-before)
}

// ask asks for -request until ctx is done: by one Reserve, or by TryReserve every interval.
func (w *workload) ask(ctx context.Context) (oomori.Reservation, error) {
	if w.o.wait == "reserve" {
		return w.g.Reserve(ctx, w.o.request)
	}
	for {
		r, err := w.g.TryReserve(w.o.request)
		if err == nil || ctx.Err() != nil {
			return r, err
		}
		time.Sleep(w.o.interval)
	}
}

// waiters keeps -live as a list of nodes and asks by Reserve for -size bytes again and again, one call at a time.
// Each buffer is written and dropped at once, so where two of them do not fit in the room
// the next call waits until a collection has found the last buffer.
// It prints how long each call waited and the guard's calls meanwhile.
func (w *workload) waiters() error {
	if w.g == nil {
		return errors.New("the waiters workload needs a guard")
	}
	chain := newChain(w.o.live)
	start := time.Now()
	ctx, cancel := context.WithDeadline(context.Background(), start.Add(w.o.duration))
	defer cancel()
	n := 0
	for {
		w.quiet(start)
		before := w.g.Stats().FreeCalls
		asked := time.Now()
		r, err := w.g.Reserve(ctx, w.o.size)
		if err != nil {
			if ctx.Err() == nil {
				return err
			}

			break
		}
		n++
		fmt.Printf("WAIT n=%d at_ms=%d waited_ms=%d calls=%d\n",
			n, asked.Sub(start).Milliseconds(), time.Since(asked).Milliseconds(), w.g.Stats().FreeCalls-before)
		touch(make([]byte, w.o.size))
		r.Release()
	}
	runtime.KeepAlive(chain)
	s := w.g.Stats()
	fmt.Printf("SUMMARY waiters=%d free_calls=%d free_helped=%d own_gap=%q\n", n, s.FreeCalls, s.FreeCallsHelped, ownGap())

	return nil
}

// admission records an admission at now, and the longest time between two so far.
func (w *workload) admission(now time.Time) {
	nowNs := now.UnixNano()
	noAdmit(&w.longest, nowNs-w.lastAdmit.Swap(nowNs))
}

// noAdmit raises longest to d when d is longer.
func noAdmit(longest *atomic.Int64, d int64) {
	for {
		old := longest.Load()
		if d <= old || longest.CompareAndSwap(old, d) {
			return
		}
	}
}

// ownGap returns the ceiling the environment gives a build of plan 017, and the empty string for today's rule.
func ownGap() string {
	return os.Getenv(ownGapEnv)
}
