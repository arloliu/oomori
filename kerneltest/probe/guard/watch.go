package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/arloliu/oomori"
)

// watch runs a guard for duration and prints its state, total, tightest term and levels whenever they change,
// so that a script can change the cgroup of the process from outside and see what the guard reads.
func watch(interval, duration time.Duration) error {
	g, err := oomori.New(oomori.WithInterval(interval))
	if err != nil {
		return err
	}
	defer func() { _ = g.Close() }()

	fmt.Println("READY")
	start := time.Now()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	last := ""
	for time.Since(start) < duration {
		<-tick.C
		s := g.Stats()
		var levels []string
		for _, lv := range s.Cgroups {
			levels = append(levels, fmt.Sprintf("%s:limit=%d,usage=%d", lv.Path, lv.Limit, lv.Usage))
		}
		line := fmt.Sprintf("state=%v total=%d tightest=%s levels=%s error=%v",
			s.State, s.Total, s.Tightest, strings.Join(levels, ";"), s.LastError)
		// The usage moves on every sample; the line is printed when anything else changes.
		key := fmt.Sprintf("%v %d %s %d %v", s.State, s.Total, s.Tightest, len(s.Cgroups), s.LastError)
		if key != last {
			fmt.Printf("t=%s %s\n", time.Since(start).Round(time.Millisecond), line)
			last = key
		}
	}

	return nil
}
