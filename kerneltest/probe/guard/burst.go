package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arloliu/oomori"
)

// counted reads what the Go runtime counts against GOMEMLIMIT: its total minus what it released.
// Each caller passes its own samples, so calls from several goroutines do not share them.
func counted(s []metrics.Sample) int64 {
	metrics.Read(s)

	return int64(s[0].Value.Uint64() - s[1].Value.Uint64()) //nolint:gosec // far below 2^63
}

func runtimeSamples() []metrics.Sample {
	return []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
}

// burst drives reservations of size bytes through the guard in workers goroutines,
// each reserving with Reserve, filling the buffer, releasing the reservation and dropping the buffer after hold.
//
// A ticker at the guard's interval reads the runtime as the sampler does,
// and records per tick how far the counted memory rose and how far it rose beyond the bytes admitted in that tick.
// Each admission also reads the runtime synchronously and records how far it is from the last tick:
// beyond the bytes admitted since the tick, and beyond the buffers whose making began since the tick.
// The runtime maps a buffer when it is made,
// and its reservation is held from admission until a sample after its release,
// so the second is what the guard has not accounted for;
// the first also counts buffers admitted before the tick and made after it.
// The ticker is not the guard's own sampler: the two run at the same interval and are not aligned.
func burst(interval, duration time.Duration, workers int, size int64, hold time.Duration, limit uint64, free bool) error {
	opts := []oomori.Option{oomori.WithInterval(interval)}
	if !free {
		opts = append(opts, oomori.WithoutFreeOSMemory())
	}
	// A limit of 0 leaves GOMEMLIMIT unset and gives no bound, so the cgroup levels decide.
	if limit > 0 {
		debug.SetMemoryLimit(int64(limit)) //nolint:gosec // a flag well below 2^63
		opts = append(opts, oomori.WithMemoryLimit(limit))
	}
	g, err := oomori.New(opts...)
	if err != nil {
		return err
	}
	defer g.Close()

	var admitted, lastTick, admittedAtTick, made, madeAtTick atomic.Int64
	var mu sync.Mutex
	var lags, unaccountedLags, beyondMade []int64
	lastAdmission, widestStall := time.Now(), time.Duration(0)

	s := runtimeSamples()
	lastTick.Store(counted(s))
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			own := runtimeSamples()
			for ctx.Err() == nil {
				r, err := g.Reserve(ctx, size)
				if err != nil {
					continue
				}
				// Read before the buffer is made, so the lag holds only what the runtime gained before this admission.
				before := admitted.Add(size) - size
				lag := counted(own) - lastTick.Load()
				unaccounted := lag - (before - admittedAtTick.Load())
				unmade := lag - (made.Load() - madeAtTick.Load())
				mu.Lock()
				widestStall = max(widestStall, time.Since(lastAdmission))
				lastAdmission = time.Now()
				lags = append(lags, lag)
				unaccountedLags = append(unaccountedLags, unaccounted)
				beyondMade = append(beyondMade, unmade)
				mu.Unlock()
				made.Add(size)
				buf := make([]byte, size)
				for i := 0; i < len(buf); i += 4096 {
					buf[i] = 1
				}
				r.Release()
				time.Sleep(hold)
				runtime.KeepAlive(buf)
			}
		})
	}

	var gains, unaccountedGains []int64
	var widest time.Duration
	prevAt := time.Now()
	tick := time.NewTicker(interval)
	defer tick.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case at := <-tick.C:
			c, a := counted(s), admitted.Load()
			gains = append(gains, c-lastTick.Load())
			unaccountedGains = append(unaccountedGains, c-lastTick.Load()-(a-admittedAtTick.Load()))
			lastTick.Store(c)
			admittedAtTick.Store(a)
			madeAtTick.Store(made.Load())
			widest = max(widest, at.Sub(prevAt))
			prevAt = at
		}
	}
	wg.Wait()
	// A stall that lasts until the end has no admission after it.
	widestStall = max(widestStall, time.Since(lastAdmission))

	total := g.Stats().Total
	var gc runtime.MemStats
	runtime.ReadMemStats(&gc)
	pct := func(v int64) string { return fmt.Sprintf("%.2f%%", 100*float64(v)/float64(total)) }
	fmt.Printf("mode=burst free=%t interval=%v workers=%d size=%d hold=%v gomaxprocs=%d gogc=%s gomemlimit=%d total=%d ticks=%d widest_tick=%v admissions=%d gcs=%d rejections=%d\n",
		free, interval, workers, size, hold, runtime.GOMAXPROCS(0), os.Getenv("GOGC"), limit, total,
		len(gains), widest.Round(time.Millisecond), len(lags), gc.NumGC, g.Stats().Rejections)
	fmt.Printf("gain_per_tick max=%s p99=%s  beyond_admitted max=%s p99=%s\n",
		pct(slices.Max(gains)), pct(p99(gains)), pct(slices.Max(unaccountedGains)), pct(p99(unaccountedGains)))
	end := g.Stats()
	m := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/free:bytes"}, {Name: "/gc/heap/live:bytes"}}
	metrics.Read(m)
	fmt.Printf("widest_gap_between_admissions=%v\n", widestStall.Round(time.Millisecond))
	fmt.Printf("at_end tightest=%q budget=%d available=%d held=%d runtime_total=%d released=%d heap_free=%d heap_live=%d\n",
		end.Tightest, end.Budget, end.Available, end.Held,
		m[0].Value.Uint64(), m[1].Value.Uint64(), m[2].Value.Uint64(), m[3].Value.Uint64())
	if len(lags) > 0 {
		fmt.Printf("sync_read_ahead_of_tick max=%s p99=%s  beyond_admitted max=%s p99=%s  beyond_made max=%s p99=%s\n",
			pct(slices.Max(lags)), pct(p99(lags)), pct(slices.Max(unaccountedLags)), pct(p99(unaccountedLags)),
			pct(slices.Max(beyondMade)), pct(p99(beyondMade)))
	}

	return nil
}

func p99(v []int64) int64 {
	s := slices.Clone(v)
	slices.Sort(s)

	return s[len(s)*99/100]
}
