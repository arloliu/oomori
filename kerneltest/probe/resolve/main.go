// Command resolve prints what oomori's own resolver finds for the calling process:
// the visible cgroup levels and the mount each came through, what each level reads,
// and the two numbers the library reports.
//
// The guest scripts run it under real mounts and compare the lines with what each mount should give.
package main

import (
	"flag"
	"fmt"

	"github.com/arloliu/oomori"
	"github.com/arloliu/oomori/internal/cgroup"
)

func main() {
	// The comparison with automemlimit reads one line in the form its own probe prints.
	cell := flag.String("cell", "", "print only `total` or `available`, as limit=N err=E")
	flag.Parse()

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

	levels()
	total, err := oomori.TotalMemory()
	fmt.Printf("total=%d err=%v\n", total, err)
	available, err := oomori.AvailableMemory()
	fmt.Printf("available=%d err=%v\n", available, err)
}

// levels prints the resolution and the readings.
// The two public functions resolve again on their own; this shows which mount supplied which level.
func levels() {
	res, err := cgroup.Resolve(cgroup.Proc)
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
