package main

import (
	"fmt"
	"syscall"
	"time"

	"github.com/arloliu/oomori"
)

// cpuTime returns the processor time of the process so far, user and system.
func cpuTime() (time.Duration, error) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, fmt.Errorf("getrusage: %w", err)
	}

	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano()), nil
}

// idle runs the guard with nothing else in the process, so its processor time is that of the sampler and the watchdog.
func idle(interval, duration time.Duration) error {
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
	time.Sleep(duration)
	elapsed := time.Since(began)
	after, err := cpuTime()
	if err != nil {
		return err
	}

	st := g.Stats()
	cpu := after - before
	samples := elapsed / interval
	fmt.Printf("mode=idle interval=%v elapsed=%v levels=%d tightest=%q state=%v failures=%d\n",
		interval, elapsed.Round(time.Millisecond), len(st.Levels), st.Tightest, st.State, st.Failures)
	fmt.Printf("cpu=%v per_sample=%v share_of_one_core=%.4f%%\n",
		cpu, (cpu / samples).Round(100*time.Nanosecond), 100*cpu.Seconds()/elapsed.Seconds())

	return nil
}
