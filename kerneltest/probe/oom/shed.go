package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/arloliu/oomori"
)

// queueRun is what one run of the queue workload counts.
type queueRun struct {
	q                              [][]byte
	queued, shed, peak, lowQueued  int64
	sheds, refusals, reclaims, got int
	// lowAt, criticalAt and refusedAt are when each first happened, into the run, and below 0 until then.
	lowAt, criticalAt, refusedAt time.Duration
	nextShed                     time.Time
}

// queue grows a first-in, first-out queue of buffers of -size bytes at -rate, as data that waits for a link that is down.
// Before each buffer it asks the guard, by CanAllocate alone, and reads the level.
// With -use-level it sheds a step, the oldest -shed-step of the queue, when the level is not normal, then calls Reclaim,
// and waits what Reclaim says before the next step.
// On a refusal it drops the oldest step and asks again at once; with -shed-step 0 it stops at the first refusal.
// It prints when the level first read low and critical and when the first request was refused, and what it shed.
func (w *workload) queue() error {
	if w.g == nil {
		return errors.New("the queue workload needs a guard")
	}
	r := &queueRun{lowAt: -1, criticalAt: -1, refusedAt: -1}
	start := time.Now()
	for time.Since(start) < w.o.duration {
		now := time.Since(start)
		w.byLevel(r, now)
		w.asked.Add(w.o.size)
		if !w.g.CanAllocate(w.o.size) {
			r.refusals++
			if r.refusedAt < 0 {
				r.refusedAt = now
			}
			if w.o.shedStep <= 0 {
				break
			}
			if len(r.q) > 0 {
				r.drop(w.o.shedStep)
			} else {
				time.Sleep(w.o.backoff)
			}

			continue
		}
		b := make([]byte, w.o.size)
		touch(b)
		r.q = append(r.q, b)
		r.queued += w.o.size
		r.peak = max(r.peak, r.queued)
		w.pace(start)
	}
	// ms is a time into the run in milliseconds, and -1 for what did not happen.
	ms := func(d time.Duration) int64 {
		if d < 0 {
			return -1
		}

		return d.Milliseconds()
	}
	lead := time.Duration(-1)
	if r.lowAt >= 0 && r.refusedAt >= 0 {
		lead = r.refusedAt - r.lowAt
	}
	s := w.g.Stats()
	// The processor time of this process, to tell which one took it and whether the kernel did.
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	forced, cycles := collections()
	fmt.Printf("QUEUE rate=%v size=%d use_level=%t step=%v elapsed_ms=%d low_ms=%d critical_ms=%d refused_ms=%d lead_ms=%d"+
		" queued_at_low_mib=%d peak_mib=%d final_mib=%d shed_mib=%d sheds=%d refusals=%d reclaims=%d collected=%d"+
		" level=%v available=%d budget=%d total=%d free_calls=%d cpu_user_ms=%d cpu_sys_ms=%d forced_gcs=%d gcs=%d\n",
		w.o.rate, w.o.size, w.o.useLevel, w.o.shedStep, time.Since(start).Milliseconds(),
		ms(r.lowAt), ms(r.criticalAt), ms(r.refusedAt), ms(lead),
		r.lowQueued>>20, r.peak>>20, r.queued>>20, r.shed>>20, r.sheds, r.refusals, r.reclaims, r.got,
		s.Level, s.Available, s.Budget, s.Total, s.FreeCalls,
		time.Duration(ru.Utime.Nano()).Milliseconds(), time.Duration(ru.Stime.Nano()).Milliseconds(), forced, cycles)
	runtime.KeepAlive(r.q)

	return nil
}

// byLevel notes when the level first left normal, and with -use-level sheds a step and calls Reclaim while it is not normal,
// no sooner after the last step than Reclaim said.
func (w *workload) byLevel(r *queueRun, now time.Duration) {
	lv := w.g.Level()
	if lv == oomori.LevelNormal {
		return
	}
	if lv == oomori.LevelCritical && r.criticalAt < 0 {
		r.criticalAt = now
	}
	if r.lowAt < 0 {
		r.lowAt, r.lowQueued = now, r.queued
	}
	if !w.o.useLevel || w.o.shedStep <= 0 || len(r.q) == 0 || time.Now().Before(r.nextShed) {
		return
	}
	r.drop(w.o.shedStep)
	got, err := w.g.Reclaim(context.Background())
	r.reclaims++
	if err == nil && got.Collected {
		r.got++
	}
	r.nextShed = time.Now().Add(max(got.RetryAfter, w.o.interval))
}

// drop drops the oldest step of the queue, at least one buffer.
func (r *queueRun) drop(step float64) {
	n := min(max(int(float64(len(r.q))*step), 1), len(r.q))
	for _, b := range r.q[:n] {
		r.shed += int64(len(b))
		r.queued -= int64(len(b))
	}
	clear(r.q[:n])
	r.q = r.q[n:]
	r.sheds++
}

// shed keeps -live bytes for the whole run, as bytes or as a list of nodes, and beside them -shed bytes that it drops:
// buffers of -size (bytes), or nodes of 64 bytes of which it drops the oldest run (small) or every other one (small-interleaved).
// With oldest the -shed bytes are a queue of nodes of which it drops the oldest -shed-step;
// with -interleave a node that stays live was made after each node of the queue.
// Everything is live at a collection; then it drops and calls Reclaim, again after the time Reclaim says
// while it did not collect, and prints how long the calls held it, how long after the drop one collected,
// and the available amount, the level and the cgroup's usage before and after.
// Then it allocates the dropped amount again in the same kind, and prints the usage after that:
// room the guard did not report is room all the same when the usage did not grow.
func (w *workload) shed() error {
	if w.g == nil {
		return errors.New("the shed workload needs a guard")
	}
	var live []byte
	var chain *node
	if w.o.livePointers {
		chain = newChain(w.o.live)
	} else if w.o.live > 0 {
		live = make([]byte, w.o.live)
		touch(live)
	}
	var cache [][]byte
	var nodes, beside []*node
	fill := func() {
		if w.o.shedKind == "bytes" {
			for range w.o.shed / w.o.size {
				b := make([]byte, w.o.size)
				touch(b)
				cache = append(cache, b)
			}

			return
		}
		if w.o.shedKind == "oldest" {
			// A queue of -shed bytes; with -interleave a node that stays live is made after each of its nodes.
			// The slices are made whole, so that no slice that grew is garbage beside what is dropped.
			nodes = make([]*node, 0, w.o.shed/64)
			if w.o.interleave {
				beside = make([]*node, 0, w.o.shed/64)
			}
			for range w.o.shed / 64 {
				nodes = append(nodes, written())
				if w.o.interleave {
					beside = append(beside, written())
				}
			}

			return
		}
		// Twice the amount when every other node is dropped, so that the same amount is dropped in each kind.
		n := w.o.shed / 64
		if w.o.shedKind == "small-interleaved" {
			n *= 2
		}
		for range n {
			nodes = append(nodes, written())
		}
	}
	fill()
	// Everything is live at this collection, so the estimate of the garbage does not see the drop.
	runtime.GC() //nolint:revive // the live heap the guard's estimate starts from is made by a collection
	// With -hold-cache the heap stays all live for that long first, past the guard's calls that cannot help.
	time.Sleep(3*w.o.interval + w.o.holdCache)
	before := w.g.Stats()
	usageBefore := fragReadings()[3]
	dropped := 0

	switch w.o.shedKind {
	case "bytes":
		cache = nil
	case "small":
		nodes = nil
	case "small-interleaved":
		for i := 0; i < len(nodes); i += 2 {
			nodes[i] = nil
		}
	case "oldest":
		dropped = int(float64(len(nodes)) * w.o.shedStep)
		clear(nodes[:dropped])
	default:
		return fmt.Errorf("unknown -shed-kind %q", w.o.shedKind)
	}
	ctx, cancel := context.WithTimeout(context.Background(), w.o.duration)
	defer cancel()
	start := time.Now()
	var r oomori.Reclaimed
	var err error
	var held time.Duration
	calls := 0
	for {
		called := time.Now()
		r, err = w.g.Reclaim(ctx)
		held += time.Since(called)
		calls++
		if err != nil || r.Collected {
			break
		}
		// Refused: a collection ran, or the last one ended too short a time ago.
		select {
		case <-ctx.Done():
		case <-time.After(r.RetryAfter):
		}
	}
	took := time.Since(start)
	after := w.g.Stats()
	usageAfter := fragReadings()[3]

	// The same amount again, in the same kind: into the slots that were freed, when the runtime kept them.
	kept := nodes
	switch w.o.shedKind {
	case "small-interleaved":
		for i := 0; i < len(kept); i += 2 {
			kept[i] = written()
		}
	case "oldest":
		for i := range dropped {
			nodes[i] = written()
		}
	default:
		nodes = nil
		fill()
	}
	time.Sleep(3 * w.o.interval)
	refilled := w.g.Stats()
	fmt.Printf("SHED kind=%s interleave=%t step=%v dropped=%d pointers=%t live=%d shed=%d calls=%d held_ms=%d after_ms=%d collected=%t err=%v retry_ms=%d"+
		" available_before=%d available_after=%d gained=%d level_before=%v level_after=%v"+
		" usage_before=%d usage_after=%d usage_refilled=%d available_refilled=%d free_calls=%d total=%d\n",
		w.o.shedKind, w.o.interleave, w.o.shedStep, int64(dropped)*64, w.o.livePointers, w.o.live, w.o.shed, calls, held.Milliseconds(), took.Milliseconds(),
		r.Collected, err, r.RetryAfter.Milliseconds(),
		before.Available, r.Available, r.Available-before.Available, before.Level, after.Level,
		usageBefore, usageAfter, fragReadings()[3], refilled.Available, after.FreeCalls, after.Total)
	runtime.KeepAlive(live)
	runtime.KeepAlive(chain)
	runtime.KeepAlive(cache)
	runtime.KeepAlive(kept)
	runtime.KeepAlive(nodes)
	runtime.KeepAlive(beside)

	return nil
}

// written returns a node whose memory has been written: a new span is not charged to the cgroup until then.
func written() *node {
	n := &node{}
	n.pad[0] = 1

	return n
}

// errKilled is the error of a run of -spawn in which the kernel killed a child; the probe then exits with 137.
var errKilled = errors.New("a child was killed")

// spawn runs the probe once for each entry of -spawn, all in this process's cgroup, each with the flags of this run
// and the entry's own after them; an entry is a list of name=value separated by spaces, and entries are separated by ";".
// It prints each child's lines behind "P" and its number, the cgroup's processor time every -cpu-window,
// and exits with 137 when a child was killed.
func spawn(o options) error {
	var base []string
	for i := 1; i < len(os.Args); i++ {
		if a := strings.TrimLeft(os.Args[i], "-"); a == "spawn" || a == "cpu-window" {
			i++

			continue
		} else if strings.HasPrefix(a, "spawn=") || strings.HasPrefix(a, "cpu-window=") {
			continue
		}
		base = append(base, os.Args[i])
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	killed := false
	done := make(chan struct{})
	if o.cpuWindow > 0 {
		go cpuWindows(o.cpuWindow, done)
	}
	for i, entry := range strings.Split(o.spawn, ";") {
		args := append([]string{}, base...)
		for kv := range strings.FieldsSeq(entry) {
			args = append(args, "-"+kv)
		}
		cmd := exec.Command(os.Args[0], args...) //nolint:gosec // the probe runs itself
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			return err
		}
		wg.Go(func() {
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			for sc.Scan() {
				fmt.Printf("P%d %s\n", i, sc.Text())
			}
			code := 0
			if err := cmd.Wait(); err != nil {
				code = cmd.ProcessState.ExitCode()
				if code < 0 {
					// Killed by a signal: the kernel's kill is SIGKILL.
					code = 137
				}
			}
			fmt.Printf("CHILD %d exit=%d args=%q\n", i, code, entry)
			if code == 137 {
				mu.Lock()
				killed = true
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	close(done)
	if killed {
		return errKilled
	}

	return nil
}

// cpuWindows prints, every window until done, what the process's cgroup used of the processor since the last line.
func cpuWindows(window time.Duration, done <-chan struct{}) {
	start := time.Now()
	last, err := cpuStat()
	if err != nil {
		fmt.Println("CPUWIN error:", err)

		return
	}
	lastBusy, lastSteal := machineTicks()
	t := time.NewTicker(window)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		now, err := cpuStat()
		if err != nil {
			fmt.Println("CPUWIN error:", err)

			return
		}
		busy, steal := machineTicks()
		fmt.Printf("CPUWIN t_ms=%d usage_usec=%d periods=%d throttled=%d throttled_usec=%d system_usec=%d mem_usage=%d limit_hits=%d"+
			" machine_busy_ms=%d machine_steal_ms=%d\n",
			time.Since(start).Milliseconds(), now[0]-last[0], now[1]-last[1], now[2]-last[2], now[3]-last[3],
			now[4]-last[4], now[5], now[6]-last[6], (busy-lastBusy)*10, (steal-lastSteal)*10)
		last, lastBusy, lastSteal = now, busy, steal
	}
}

// cpuStat returns, for the process's own cgroup, the processor time used in microseconds, the periods of its quota,
// the periods it was throttled in and the time it was throttled in microseconds;
// then the processor time spent in the kernel, the memory charged now and how often a charge met the limit.
// The last three are 0 where their files cannot be read.
func cpuStat() ([7]uint64, error) {
	dir, mem, v2 := cgroupDirs()
	if dir == "" {
		return [7]uint64{}, errors.New("no cpu cgroup in /proc/self/cgroup")
	}
	stat, err := os.ReadFile(dir + "/cpu.stat")
	if err != nil {
		return [7]uint64{}, err
	}
	var s [7]uint64
	for line := range strings.SplitSeq(string(stat), "\n") {
		name, value, _ := strings.Cut(line, " ")
		n, _ := strconv.ParseUint(value, 10, 64)
		switch name {
		case "usage_usec":
			s[0] = n
		case "nr_periods":
			s[1] = n
		case "nr_throttled":
			s[2] = n
		case "throttled_usec":
			s[3] = n
		case "throttled_time":
			s[3] = n / 1000
		case "system_usec":
			s[4] = n
		default:
		}
	}
	if !v2 {
		usage, err := os.ReadFile(dir + "/cpuacct.usage")
		if err != nil {
			return [7]uint64{}, err
		}
		n, _ := strconv.ParseUint(strings.TrimSpace(string(usage)), 10, 64)
		s[0] = n / 1000
		// In ticks of a hundredth of a second.
		s[4] = statField(dir+"/cpuacct.stat", "system") * 10000
	}
	if mem != "" {
		s[5], s[6] = statField(mem+"/memory.usage_in_bytes", ""), statField(mem+"/memory.failcnt", "")
	} else if v2 {
		s[5], s[6] = statField(dir+"/memory.current", ""), statField(dir+"/memory.events", "max")
	}

	return s, nil
}

// machineTicks returns, from the first line of /proc/stat in ticks of a hundredth of a second,
// the time the whole machine was busy and the time its hypervisor ran something else, or 0 for both when it cannot be read.
// A window in which the cgroup used more than the work explains is the machine's doing when these rise with it.
func machineTicks() (busy, steal uint64) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	line, _, _ := strings.Cut(string(data), "\n")
	// cpu user nice system idle iowait irq softirq steal
	f := strings.Fields(line)
	if len(f) < 9 {
		return 0, 0
	}
	for i, v := range f[1:9] {
		n, _ := strconv.ParseUint(v, 10, 64)
		switch i {
		case 3, 4:
		case 7:
			steal = n
		default:
			busy += n
		}
	}

	return busy, steal
}

// cgroupDirs returns the directories of the process's own cgroup for the processor and, in version 1, for the memory,
// and whether the first is of version 2; the first is empty when there is none.
func cgroupDirs() (dir, mem string, v2 bool) {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", "", false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 {
			continue
		}
		switch {
		case strings.Contains(","+f[1]+",", ",cpuacct,"):
			dir, v2 = "/sys/fs/cgroup/cpu,cpuacct"+f[2], false
		case f[1] == "memory":
			mem = "/sys/fs/cgroup/memory" + f[2]
		case f[0] == "0" && f[1] == "" && dir == "":
			dir, v2 = "/sys/fs/cgroup"+f[2], true
		default:
		}
	}

	return dir, mem, v2
}

// statField returns the number after name in a file of "name number" lines, the file's one number for an empty name,
// and 0 when there is none.
func statField(path, name string) uint64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		value := line
		if name != "" {
			var found bool
			if value, found = strings.CutPrefix(line, name+" "); !found {
				continue
			}
		}
		n, _ := strconv.ParseUint(strings.TrimSpace(value), 10, 64)

		return n
	}

	return 0
}
