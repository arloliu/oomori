package main

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/metrics"
	"sync"
	"time"

	"github.com/arloliu/oomori"
)

// fill keeps -live bytes for the whole run and, with -shed, makes a free heap of that many bytes:
// it writes them, drops them and collects, without returning them to the system.
// At -fill-at into the run it writes and keeps buffers of -size, at -rate with -workers goroutines,
// until it wrote -fill bytes or, with -fill-past at 0 or more, until the budget of its guard is that far under 0.
// It asks the guard nothing: a watcher prints the level of every sample that changes it.
func (w *workload) fill() error {
	if w.g == nil {
		return errors.New("the fill workload needs a guard")
	}
	start := time.Now()
	done := make(chan struct{})
	var watcher sync.WaitGroup
	watcher.Go(func() { w.watchLevel(start, done) })

	live := make([]byte, w.o.live)
	touch(live)
	if w.o.shed > 0 {
		touch(make([]byte, w.o.shed))
		runtime.GC()
	}
	fmt.Printf("FILL_READY t_ms=%d heap_free=%d\n", time.Since(start).Milliseconds(), heapFree())

	var (
		mu   sync.Mutex
		kept [][]byte
	)
	if w.o.fill > 0 {
		time.Sleep(time.Until(start.Add(w.o.fillAt)))
		began := time.Now()
		var workers sync.WaitGroup
		for range w.o.workers {
			workers.Go(func() {
				for w.asked.Load() < w.o.fill && (w.o.fillPast < 0 || w.g.Stats().Budget > -w.o.fillPast) {
					w.asked.Add(w.o.size)
					w.pace(began)
					b := make([]byte, w.o.size)
					touch(b)
					w.allocated.Add(w.o.size)
					mu.Lock()
					kept = append(kept, b)
					mu.Unlock()
				}
			})
		}
		workers.Wait()
		took := time.Since(began)
		fmt.Printf("FILL_DONE t_ms=%d wrote=%d took_ms=%d mib_per_s=%.0f\n", time.Since(start).Milliseconds(),
			w.allocated.Load(), took.Milliseconds(), float64(w.allocated.Load())/(1<<20)/took.Seconds())
	}
	time.Sleep(time.Until(start.Add(w.o.duration)))
	close(done)
	watcher.Wait()
	w.report("SUMMARY", time.Since(start))
	runtime.KeepAlive(live)
	runtime.KeepAlive(kept)

	return nil
}

// heapFree returns the free heap the runtime holds, which the guard counts as spare.
func heapFree() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(s)

	return s[0].Value.Uint64()
}

// watchLevel prints the level sample by sample: it polls the statistics ten times an interval,
// takes a changed time of the last sample for a new sample, and prints a line when the level differs from the sample before,
// and one every second.
// A change from normal to critical is a skip.
// Where the watcher itself was late by an interval or more since the sample before, a sample may have passed unseen,
// and the change is counted as unobserved instead.
// It also adds up the time of the samples that read low or critical with a budget at or above the band of low and its hysteresis,
// which a level read from the budget never does.
func (w *workload) watchLevel(start time.Time, done <-chan struct{}) {
	var (
		seen, lastPoll          time.Time
		prev                    = oomori.LevelNormal
		prevBudget              int64
		samples, skips, unseen  int
		firstLow, firstCritical int64 = -1, -1
		worstPoll, worstSample  time.Duration
		aboveBand               time.Duration
		lowShare                = 0.1
		pollGap                 time.Duration
		nextSecond              = start.Add(time.Second)
		tick                    = time.NewTicker(w.o.interval / 10)
		line                    = func(what string, s oomori.MemoryStats, gap time.Duration) {
			fmt.Printf("%s t_ms=%d from=%v to=%v budget_before=%d budget=%d available=%d sample_gap_ms=%d poll_gap_ms=%d"+
				" heap_free=%d free_calls=%d tightest=%q\n", what, time.Since(start).Milliseconds(), prev, s.Level, prevBudget, s.Budget,
				s.Available, gap.Milliseconds(), pollGap.Milliseconds(), heapFree(), s.FreeCalls, s.Tightest)
		}
	)
	defer tick.Stop()
	if w.o.low >= 0 {
		lowShare = w.o.low
	}
	for {
		select {
		case <-done:
			fmt.Printf("LEVELS samples=%d skips=%d unobserved=%d first_low_ms=%d first_critical_ms=%d worst_sample_gap_ms=%d worst_poll_gap_ms=%d"+
				" above_band_ms=%d\n", samples, skips, unseen, firstLow, firstCritical, worstSample.Milliseconds(), worstPoll.Milliseconds(),
				aboveBand.Milliseconds())

			return
		case <-tick.C:
		}
		now := time.Now()
		if !lastPoll.IsZero() {
			pollGap = max(pollGap, now.Sub(lastPoll))
			worstPoll = max(worstPoll, now.Sub(lastPoll))
		}
		lastPoll = now
		s := w.g.Stats()
		if s.LastSuccess.Equal(seen) {
			continue
		}
		var gap time.Duration
		if !seen.IsZero() {
			gap = s.LastSuccess.Sub(seen)
			worstSample = max(worstSample, gap)
		}
		seen = s.LastSuccess
		samples++
		at := time.Since(start).Milliseconds()
		if s.Level != oomori.LevelNormal && firstLow < 0 {
			firstLow = at
		}
		if s.Level == oomori.LevelCritical && firstCritical < 0 {
			firstCritical = at
		}
		// The default hysteresis is 2% of the total.
		if s.Level != oomori.LevelNormal && float64(s.Budget) >= (lowShare+0.02)*float64(s.Total) {
			aboveBand += gap
		}
		if s.Level != prev {
			if prev == oomori.LevelNormal && s.Level == oomori.LevelCritical {
				if pollGap >= w.o.interval {
					unseen++
				} else {
					skips++
				}
			}
			line("LEVEL", s, gap)
		} else if now.After(nextSecond) {
			line("LEVELSEC", s, gap)
		}
		if now.After(nextSecond) {
			nextSecond = nextSecond.Add(time.Second)
		}
		prev, prevBudget, pollGap = s.Level, s.Budget, 0
	}
}
