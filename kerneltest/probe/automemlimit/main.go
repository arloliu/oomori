// Command automemlimit prints the memory limit that automemlimit finds for the calling process.
//
// The three releases under comparison share one module path,
// so one module cannot require more than one of them.
// go.mod pins the newest; v0.7.4.mod and v0.7.5.mod are alternatives for go build -modfile.
package main

import (
	"fmt"

	"github.com/KimMachineGun/automemlimit/memlimit"
)

func main() {
	limit, err := memlimit.FromCgroup()
	fmt.Printf("limit=%d err=%v\n", limit, err)
}
