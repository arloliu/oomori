package main

import (
	"fmt"
	"sync"
	"syscall"
	"time"

	"github.com/arloliu/oomori"
)

// usage is the processor time of the process so far.
type usage struct{ user, system time.Duration }

func (u usage) total() time.Duration { return u.user + u.system }

func (u usage) sub(v usage) usage { return usage{u.user - v.user, u.system - v.system} }

// cpuTime returns the processor time of the process so far, user and system apart.
func cpuTime() (usage, error) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return usage{}, fmt.Errorf("getrusage: %w", err)
	}

	return usage{time.Duration(ru.Utime.Nano()), time.Duration(ru.Stime.Nano())}, nil
}

// report prints the processor time spent over elapsed, per wake-up of every interval and as a share of one core.
func report(u usage, elapsed, interval time.Duration) {
	n := elapsed / interval
	fmt.Printf("cpu=%v per_interval=%v user=%v system=%v share_of_one_core=%.4f%%\n",
		u.total(), (u.total() / n).Round(100*time.Nanosecond), (u.user / n).Round(100*time.Nanosecond),
		(u.system / n).Round(100*time.Nanosecond), 100*u.total().Seconds()/elapsed.Seconds())
}

// control runs, without a guard, tickers goroutines that wake every interval and do nothing, for duration,
// and prints the processor time of the process as idle does.
// With 0 tickers it measures the runtime alone; with 2, the wake-ups of the sampler and the watchdog without their work.
func control(interval, duration time.Duration, tickers int) error {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range tickers {
		wg.Go(func() {
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
				}
			}
		})
	}

	before, err := cpuTime()
	if err != nil {
		return err
	}
	began := time.Now()
	time.Sleep(duration)
	elapsed := time.Since(began)
	after, err := cpuTime()
	close(stop)
	wg.Wait()
	if err != nil {
		return err
	}

	fmt.Printf("mode=control interval=%v tickers=%d elapsed=%v\n", interval, tickers, elapsed.Round(time.Millisecond))
	report(after.sub(before), elapsed, interval)

	return nil
}

// idle runs the guard with nothing else in the process, so its processor time is that of the sampler and the watchdog.
func idle(interval, duration, poll time.Duration) error {
	g, err := oomori.New(oomori.WithInterval(interval))
	if err != nil {
		return err
	}
	defer g.Close()

	before, err := cpuTime()
	if err != nil {
		return err
	}
	began := time.Now()
	oldest, unhealthy := freshness(g, duration, poll)
	elapsed := time.Since(began)
	after, err := cpuTime()
	if err != nil {
		return err
	}

	st := g.Stats()
	fmt.Printf("mode=idle interval=%v elapsed=%v levels=%d tightest=%q state=%v failures=%d oldest=%v unhealthy_polls=%d\n",
		interval, elapsed.Round(time.Millisecond), len(st.Cgroups), st.Tightest, st.State, st.Failures,
		oldest.Round(time.Millisecond), unhealthy)
	report(after.sub(before), elapsed, interval)

	return nil
}

// freshness polls the guard every poll for duration and returns the oldest its last successful sample got,
// and how many polls found it not healthy; with poll 0 it only sleeps, so that the processor time is the guard's alone.
func freshness(g *oomori.Guard, duration, poll time.Duration) (time.Duration, int) {
	if poll <= 0 {
		time.Sleep(duration)

		return 0, 0
	}
	var oldest time.Duration
	unhealthy := 0
	t := time.NewTicker(poll)
	defer t.Stop()
	for stop := time.After(duration); ; {
		select {
		case <-stop:
			return oldest, unhealthy
		case now := <-t.C:
			st := g.Stats()
			if !st.LastSuccess.IsZero() {
				oldest = max(oldest, now.Sub(st.LastSuccess))
			}
			if st.State != oomori.StateHealthy {
				unhealthy++
			}
		}
	}
}
