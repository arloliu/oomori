package oomori_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/arloliu/oomori"
)

// These examples keep the calls the README shows in step with the API.
// Those that read the machine have no expected output and are only compiled;
// the others run on Unlimited, which answers the same on every machine.

// A guard is created once, shared, and asked before each allocation.
func Example() { //nolint:testableexamples // what it prints depends on the machine
	g, err := oomori.New()
	if err != nil {
		fmt.Println(err)
		return
	}
	defer g.Close()

	msg := []byte("payload")
	if !g.CanAllocate(int64(len(msg))) {
		fmt.Println("memory is short: refuse, drop or shed")
		return
	}

	st := g.Stats()
	fmt.Printf("state=%s level=%s available=%d of %d, tightest=%s, rejections=%d\n",
		st.State, st.Level, st.Available, st.Total, st.Tightest, st.Rejections)
}

// The options of New.
func ExampleNew() { //nolint:testableexamples // what it prints depends on the machine
	g, err := oomori.New(
		oomori.WithInterval(500*time.Millisecond), // sample less often
		oomori.WithSafetyMargin(0.1),              // keep back 10% of the total
		oomori.WithLowLevel(0.2),                  // turn low earlier
		oomori.WithMemoryLimitString("512Mi"),     // an upper bound, for a container
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer g.Close()

	fmt.Println(g.Available())
}

// The two functions need no guard; they read files on every call.
func ExampleTotalMemory() { //nolint:testableexamples // what it prints depends on the machine
	total, err := oomori.TotalMemory()
	if err != nil {
		fmt.Println(err)
		return
	}
	available, err := oomori.AvailableMemory()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("%d of %d bytes are left\n", available, total)
}

// A program that must start when New fails runs on with a guard that admits everything.
// It stops on a setting that is wrong, which is a mistake to fix and not a machine that cannot be read.
func ExampleNew_fallback() { //nolint:testableexamples // what it prints depends on the machine
	g, err := oomori.New()
	if errors.Is(err, oomori.ErrInvalidConfig) {
		fmt.Println(err) // an option or OOMORI_MEMORY_LIMIT is not valid
		return
	}
	if err != nil {
		fmt.Printf("memory guard is off: %v\n", err)
		g = oomori.Unlimited()
	}
	defer g.Close()

	fmt.Println(g.Stats().State)
}

// Unlimited admits every request and reads nothing.
// The same guard stands in for a real one in tests.
func ExampleUnlimited() {
	g := oomori.Unlimited()
	defer g.Close()

	fmt.Println(g.CanAllocate(1<<40), g.Stats().State)
	// Output: true unsupported
}

// admitter is the one call this program makes: a *oomori.Guard satisfies it, and so does a type of a test.
type admitter interface {
	CanAllocate(bytes int64) bool
}

// full refuses every request.
type full struct{}

func (full) CanAllocate(int64) bool { return false }

// Guard is a struct, so a test that needs a refusal puts a type of its own behind an interface of the program.
func ExampleGuard_inTests() {
	handle := func(g admitter, msg []byte) string {
		if !g.CanAllocate(int64(len(msg))) {
			return "refused"
		}

		return "handled"
	}

	g := oomori.Unlimited()
	defer g.Close()

	fmt.Println(handle(g, []byte("payload")))
	fmt.Println(handle(full{}, []byte("payload")))
	// Output:
	// handled
	// refused
}

// A reservation takes its size out of the available amount until it is released.
func ExampleGuard_reserve() {
	g := oomori.Unlimited()
	defer g.Close()

	const size = 1 << 20
	r, err := g.TryReserve(size)
	if errors.Is(err, oomori.ErrInsufficientMemory) {
		fmt.Println("no room")
		return
	}
	if err != nil {
		fmt.Println(err) // ErrStale, ErrClosed or ErrInvalidSize
		return
	}

	buf := make([]byte, size)
	for i := range buf {
		buf[i] = 1
	}

	r.Release() // once the memory has been written, not before
	fmt.Println("released")
	// Output: released
}

// A program sheds when the level leaves normal, then asks for the room back.
func ExampleGuard_shed() {
	g := oomori.Unlimited()
	defer g.Close()

	dropOldest := func(part float64) { fmt.Println("dropped", part) } // the program's own shedding

	level := g.Level()
	if level == oomori.LevelNormal {
		fmt.Println("nothing to shed")
		return
	}

	part := 0.1
	if level == oomori.LevelCritical {
		part = 0.5 // critical can come with no low before it
	}
	dropOldest(part)

	r, err := g.Reclaim(context.Background())
	if err != nil {
		fmt.Println(err)
		return
	}
	if !r.Collected {
		fmt.Println("too soon after the last collection; ask again in", r.RetryAfter)
	}
	fmt.Println("available after shedding:", r.Available)
	// Output: nothing to shed
}
