// Command resolve prints what oomori's own resolver finds for the calling process:
// the visible cgroup levels and the mount each came through, what each level reads,
// and the two numbers the library reports.
//
// The guest scripts run it under real mounts and compare the lines with what each mount should give.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/arloliu/oomori"
	"github.com/arloliu/oomori/internal/cgroup"
)

func main() {
	// The comparison with automemlimit reads one line in the form its own probe prints.
	cell := flag.String("cell", "", "print only `total` or `available`, as limit=N err=E")
	pause := flag.String("pause", "", "hold the resolver before the call `step`, mountinfo2 or mountid1 for instance, "+
		"until a line on standard input; print only the resolution")
	flag.Parse()

	if *pause != "" {
		levels(&pausing{Source: cgroup.Proc, step: *pause})

		return
	}

	switch *cell {
	case "total":
		n, err := oomori.TotalMemory()
		fmt.Printf("limit=%d err=%v\n", n, err)

		return
	case "available":
		n, err := oomori.AvailableMemory()
		fmt.Printf("limit=%d err=%v\n", n, err)

		return
	}

	levels(cgroup.Proc)
	total, err := oomori.TotalMemory()
	fmt.Printf("total=%d err=%v\n", total, err)
	available, err := oomori.AvailableMemory()
	fmt.Printf("available=%d err=%v\n", available, err)
}

// levels prints the resolution and the readings.
// The two public functions resolve again on their own; this shows which mount supplied which level.
func levels(src cgroup.Source) {
	res, err := cgroup.Resolve(src)
	if err != nil {
		fmt.Printf("resolution err=%v\n", err)

		return
	}
	defer func() { _ = res.Close() }()

	fmt.Printf("resolution version=%d path=%s levels=%d\n", res.Version, res.Path, len(res.Levels))
	for _, lv := range res.Levels {
		fmt.Printf("level path=%s memory=%t mount=%d point=%s root=%s\n",
			lv.Path, lv.Memory, lv.Mount.ID, lv.Mount.Point, lv.Mount.Root)
	}
	readings, err := res.Read()
	if err != nil {
		fmt.Printf("readings err=%v\n", err)

		return
	}
	for _, rd := range readings {
		fmt.Printf("reading path=%s limited=%t limit=%d usage=%d inactive_file=%d\n",
			rd.Path, rd.Limited, rd.Limit, rd.Usage, rd.InactiveFile)
	}
}

// pausing is the process's own Source, held before one of its calls so that a script can change the mounts there.
// It numbers the calls of each kind from 1, and prints every mount ID it returns.
type pausing struct {
	cgroup.Source

	step      string
	mountinfo int
	mountID   int
}

func (p *pausing) Mountinfo() (io.ReadCloser, error) {
	p.mountinfo++
	p.hold(fmt.Sprintf("mountinfo%d", p.mountinfo))

	return p.Source.Mountinfo()
}

func (p *pausing) MountID(f *os.File) (int, error) {
	p.mountID++
	p.hold(fmt.Sprintf("mountid%d", p.mountID))
	id, err := p.Source.MountID(f)
	if err == nil {
		fmt.Printf("mountid %d of %s\n", id, f.Name())
	}

	return id, err
}

// hold prints PAUSE and the step, and waits for a line, when the call is the step it was given.
func (p *pausing) hold(step string) {
	if step != p.step {
		return
	}
	fmt.Println("PAUSE", step)
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}
