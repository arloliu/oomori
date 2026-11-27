// Command automemlimit prints the memory limit that automemlimit finds for the calling process:
// from its cgroup reader alone, or with -fallback from that reader and then the memory of the machine.
//
// The three releases under comparison share one module path,
// so one module cannot require more than one of them.
// go.mod pins the newest; v0.7.4.mod and v0.7.5.mod are alternatives for go build -modfile.
package main

import (
	"flag"
	"fmt"

	"github.com/KimMachineGun/automemlimit/memlimit"
)

func main() {
	fallback := flag.Bool("fallback", false, "compose the cgroup reader with the memory of the machine, through memlimit.ApplyFallback")
	flag.Parse()

	provider := memlimit.Provider(memlimit.FromCgroup)
	if *fallback {
		provider = memlimit.ApplyFallback(memlimit.FromCgroup, memlimit.FromSystem)
	}
	limit, err := provider()
	fmt.Printf("limit=%d err=%v\n", limit, err)
}
