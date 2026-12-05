package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/arloliu/oomori"
)

// churn reserves 1 to 8 MiB, fills it, releases it and keeps the buffer up to 50 ms, until stop is closed.
func churn(g *oomori.Guard, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		size := int64(1+rand.IntN(8)) << 20 //nolint:gosec // a load, not a secret
		r, err := g.TryReserve(size)
		if err != nil {
			time.Sleep(time.Millisecond) // a rejected request waits a little before it tries again
			continue
		}
		buf := make([]byte, size)
		for i := 0; i < len(buf); i += 4096 {
			buf[i] = 1
		}
		r.Release()
		time.Sleep(time.Duration(rand.IntN(50)) * time.Millisecond) //nolint:gosec // a load, not a secret
	}
}

// spin keeps one processor busy until stop is closed.
func spin(stop <-chan struct{}) {
	for n := 0; ; n++ {
		if n%1024 == 0 {
			select {
			case <-stop:
				return
			default:
			}
		}
	}
}

// degraded runs the guard under churn and counts its samples by polling Stats ten times an interval.
// A failed sample leaves the guard degraded for one interval, so no failure falls between two polls.
func degraded(interval, duration time.Duration, workers, spinners int) error {
	g, err := oomori.New(oomori.WithInterval(interval))
	if err != nil {
		return err
	}
	defer g.Close()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() { churn(g, stop) })
	}
	for range spinners {
		wg.Go(func() { spin(stop) })
	}
	defer wg.Wait()
	defer close(stop)

	var succeeded, failed, polls, degradedPolls, stalePolls int
	errs := map[string]int{}
	var widest time.Duration
	prev := g.Stats()
	began := time.Now()
	nextReport := began.Add(time.Minute)
	poll := time.NewTicker(interval / 10)
	defer poll.Stop()
	for now := range poll.C {
		st := g.Stats()
		polls++
		if st.State == oomori.StateDegraded {
			degradedPolls++
		}
		if st.State == oomori.StateStale {
			stalePolls++
		}
		if !st.LastSuccess.Equal(prev.LastSuccess) {
			succeeded++
			widest = max(widest, st.LastSuccess.Sub(prev.LastSuccess))
		}
		if st.Failures > prev.Failures {
			failed += st.Failures - prev.Failures
		} else if st.Failures < prev.Failures && st.Failures > 0 {
			failed += st.Failures // a success reset the count, and new failures followed between two polls
		}
		if st.LastError != nil && st.Failures != prev.Failures {
			errs[st.LastError.Error()]++
		}
		prev = st
		if now.After(nextReport) {
			fmt.Printf("progress elapsed=%v succeeded=%d failed=%d\n", now.Sub(began).Round(time.Second), succeeded, failed)
			nextReport = nextReport.Add(time.Minute)
		}
		if now.Sub(began) >= duration {
			break
		}
	}

	fmt.Printf("mode=degraded interval=%v workers=%d spinners=%d elapsed=%v levels=%d tightest=%q\n",
		interval, workers, spinners, time.Since(began).Round(time.Second), len(prev.Cgroups), prev.Tightest)
	fmt.Printf("succeeded=%d failed=%d failed_share=%.4f%% degraded_polls=%d stale_polls=%d polls=%d widest_gap=%v rejections=%d\n",
		succeeded, failed, 100*float64(failed)/float64(max(succeeded+failed, 1)),
		degradedPolls, stalePolls, polls, widest.Round(time.Millisecond), prev.Rejections)
	reasons := make([]string, 0, len(errs))
	for e := range errs {
		reasons = append(reasons, e)
	}
	slices.Sort(reasons)
	for _, e := range reasons {
		fmt.Printf("error count=%d %s\n", errs[e], e)
	}

	return nil
}
