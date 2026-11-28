package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/arloliu/oomori"
)

// setGoLimit sets GOMEMLIMIT to ratio of oomori.TotalMemory, as memlimit does, and prints it.
func setGoLimit(ratio float64) {
	total, err := oomori.TotalMemory()
	if err != nil {
		fmt.Println("GOMEMLIMIT error:", err)

		return
	}
	limit := int64(ratio * float64(total))
	debug.SetMemoryLimit(limit)
	fmt.Printf("GOMEMLIMIT unix_ms=%d limit=%d\n", time.Now().UnixMilli(), limit)
}

// unwritten reserves -size bytes, allocates them without writing, releases the reservation,
// waits until a sample begun after the release is published, and reserves -size bytes again;
// then it writes both buffers. A second admission is an over-admission of -size bytes,
// unless -write-first wrote the first buffer before its release.
func (w *workload) unwritten() error {
	if w.g == nil {
		return errors.New("the unwritten workload needs a guard")
	}
	step := func(name string) {
		s := w.g.Stats()
		fmt.Printf("STEP %s available=%d budget=%d held=%d tightest=%q total=%d\n",
			name, s.Available, s.Budget, s.Held, s.Tightest, s.Total)
	}
	// Three intervals: the sample under way at the release, and one begun after it, are both published by then.
	settle := func() { time.Sleep(3 * w.o.interval) }

	step("start")
	r1, err := w.g.TryReserve(w.o.size)
	if err != nil {
		fmt.Printf("UNWRITTEN write_first=%t first_admitted=false second_admitted=false size=%d err=%q\n", w.o.writeFirst, w.o.size, err)

		return nil
	}
	first := make([]byte, w.o.size)
	if w.o.writeFirst {
		touch(first)
	}
	r1.Release()
	settle()
	step("after release")

	r2, err := w.g.TryReserve(w.o.size)
	second := err == nil
	var other []byte
	if second {
		other = make([]byte, w.o.size)
		touch(other)
	}
	touch(first)
	r2.Release()
	settle()
	step("after writing")
	fmt.Printf("UNWRITTEN write_first=%t first_admitted=true second_admitted=%t size=%d\n", w.o.writeFirst, second, w.o.size)
	runtime.KeepAlive(first)
	runtime.KeepAlive(other)

	return nil
}

// grow allocates -size bytes every 20 ms and keeps all of them, until the kernel kills the process,
// printing every 100 ms what it holds, the cgroup's memory.current and its memory.pressure.
func (w *workload) grow() error {
	dir, err := ownDir()
	if err != nil {
		return err
	}
	var held [][]byte
	start := time.Now()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for i := 0; time.Since(start) < w.o.duration; i++ {
		b := make([]byte, w.o.size)
		touch(b)
		held = append(held, b)
		if i%5 == 0 {
			current, _ := os.ReadFile(dir + "/memory.current")
			pressure, _ := os.ReadFile(dir + "/memory.pressure")
			fmt.Printf("PRESSURE t_ms=%d held_mib=%d current=%s %s\n", time.Since(start).Milliseconds(), int64(len(held))*w.o.size>>20,
				strings.TrimSpace(string(current)), strings.Join(strings.Fields(string(pressure)), " "))
		}
		<-tick.C
	}
	runtime.KeepAlive(held)

	return nil
}

// ownDir returns the directory of the process's own cgroup on cgroup v2.
func ownDir() (string, error) {
	path, err := ownHits()
	if err != nil {
		return "", err
	}
	dir, ok := strings.CutSuffix(path, "/memory.events")
	if !ok {
		return "", errors.New("the grow workload needs cgroup v2")
	}

	return dir, nil
}
